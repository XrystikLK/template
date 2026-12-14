package tripcommands

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

const errorRetryWait = 500 * time.Millisecond

type pconsumer struct {
	cl            *kgo.Client
	topic         string
	partition     int32
	processor     *Processor
	logger        logger
	commitTimeout time.Duration
	pollCtx       context.Context
	workCtx       context.Context

	recs     chan kgo.FetchTopicPartition
	quit     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

func newPartitionConsumer(
	cl *kgo.Client,
	topic string,
	partition int32,
	processor *Processor,
	log logger,
	commitTimeout time.Duration,
	pollCtx context.Context,
	workCtx context.Context,
) *pconsumer {
	pc := &pconsumer{
		cl:            cl,
		topic:         topic,
		partition:     partition,
		processor:     processor,
		logger:        log,
		commitTimeout: commitTimeout,
		pollCtx:       pollCtx,
		workCtx:       workCtx,
		recs:          make(chan kgo.FetchTopicPartition, 1),
		quit:          make(chan struct{}),
		done:          make(chan struct{}),
	}
	go pc.consume()
	return pc
}

func (pc *pconsumer) stop() {
	pc.stopOnce.Do(func() {
		close(pc.quit)
	})
}

func (pc *pconsumer) consume() {
	defer close(pc.done)
	for {
		select {
		case <-pc.quit:
			return
		case <-pc.pollCtx.Done():
			return
		case batch := <-pc.recs:
			failed, stopped := pc.processBatch(batch)
			if stopped {
				return
			}
			if failed != nil {
				select {
				case <-pc.quit:
					return
				case <-pc.pollCtx.Done():
					return
				default:
				}
				pc.cl.SetOffsets(map[string]map[int32]kgo.EpochOffset{
					failed.Topic: {
						failed.Partition: {
							Epoch:  failed.LeaderEpoch,
							Offset: failed.Offset,
						},
					},
				})
				timer := time.NewTimer(errorRetryWait)
				select {
				case <-pc.quit:
					timer.Stop()
					return
				case <-pc.pollCtx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			pc.cl.ResumeFetchPartitions(map[string][]int32{pc.topic: {pc.partition}})
		}
	}
}

func (pc *pconsumer) processBatch(batch kgo.FetchTopicPartition) (*kgo.Record, bool) {
	for _, rec := range batch.Records {
		select {
		case <-pc.quit:
			return nil, true
		case <-pc.pollCtx.Done():
			return nil, true
		default:
		}
		if pc.workCtx.Err() != nil {
			return nil, true
		}

		if err := pc.processor.Process(pc.workCtx, rec); err != nil {
			return rec, false
		}

		commitCtx, cancel := context.WithTimeout(pc.workCtx, pc.commitTimeout)
		err := pc.cl.CommitRecords(commitCtx, rec)
		cancel()
		if err != nil {
			if pc.logger != nil {
				pc.logger.ErrorContext(pc.workCtx, "failed to commit kafka offset",
					"topic", rec.Topic,
					"partition", rec.Partition,
					"offset", rec.Offset,
					"error", err.Error(),
				)
			}
			return rec, false
		}
	}
	return nil, false
}

type Consumer struct {
	client          *kgo.Client
	admin           *kadm.Client
	group           string
	topic           string
	commitTimeout   time.Duration
	lagPollInterval time.Duration
	processor       *Processor
	logger          logger
	metrics         metrics

	startOnce   sync.Once
	pollCtx     context.Context
	workCtx     context.Context
	cancelPoll  context.CancelFunc
	cancelWork  context.CancelFunc
	done        chan struct{}
	consumersMu sync.Mutex
	consumers   map[string]map[int32]*pconsumer
}

func NewConsumer(
	ctx context.Context,
	brokers []string,
	group string,
	topic string,
	commitTimeout time.Duration,
	lagPollInterval time.Duration,
	processor *Processor,
	log logger,
	m metrics,
) (*Consumer, error) {
	if len(brokers) == 0 {
		return nil, errors.New("kafka brokers list cannot be empty")
	}
	if commitTimeout <= 0 {
		return nil, errors.New("kafka commit timeout must be positive")
	}
	if lagPollInterval <= 0 {
		return nil, errors.New("kafka lag poll interval must be positive")
	}

	pollCtx, cancelPoll := context.WithCancel(ctx)
	workCtx, cancelWork := context.WithCancel(context.WithoutCancel(ctx))

	c := &Consumer{
		group:           group,
		topic:           topic,
		commitTimeout:   commitTimeout,
		lagPollInterval: lagPollInterval,
		processor:       processor,
		logger:          log,
		metrics:         m,
		pollCtx:         pollCtx,
		workCtx:         workCtx,
		cancelPoll:      cancelPoll,
		cancelWork:      cancelWork,
		consumers:       make(map[string]map[int32]*pconsumer),
	}

	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.OnPartitionsAssigned(c.assigned),
		kgo.OnPartitionsRevoked(c.revoked),
		kgo.OnPartitionsLost(c.lost),
	)
	if err != nil {
		cancelPoll()
		cancelWork()
		return nil, fmt.Errorf("failed to create kafka consumer client: %w", err)
	}

	c.client = client
	c.admin = kadm.NewClient(client)
	return c, nil
}

func (c *Consumer) Start(ctx context.Context) {
	c.startOnce.Do(func() {
		c.done = make(chan struct{})

		if c.logger != nil {
			c.logger.InfoContext(ctx, "kafka commands consumer started",
				"group", c.group,
				"topic", c.topic,
			)
		}

		go func() {
			defer close(c.done)
			var bgWG sync.WaitGroup
			bgWG.Add(1)
			go func() {
				defer bgWG.Done()
				c.reportLagLoop(c.pollCtx)
			}()

			c.pollLoop(c.pollCtx)
			c.stopAllConsumers()
			bgWG.Wait()
		}()
	})
}

func (c *Consumer) Shutdown(ctx context.Context) error {
	c.startOnce.Do(func() {})
	if c.cancelWork != nil {
		defer c.cancelWork()
	}
	if c.cancelPoll != nil {
		c.cancelPoll()
	}

	var shutdownErr error
	if c.done != nil {
		select {
		case <-c.done:
		case <-ctx.Done():
			shutdownErr = ctx.Err()
			if c.cancelWork != nil {
				c.cancelWork()
			}
			<-c.done
		}
	} else {
		c.stopAllConsumers()
	}

	c.client.Close()
	if c.logger != nil {
		c.logger.InfoContext(ctx, "kafka commands consumer stopped",
			"group", c.group,
			"topic", c.topic,
		)
	}
	return shutdownErr
}

func (c *Consumer) assigned(_ context.Context, cl *kgo.Client, assigned map[string][]int32) {
	c.consumersMu.Lock()
	defer c.consumersMu.Unlock()
	for topic, partitions := range assigned {
		topicConsumers, ok := c.consumers[topic]
		if !ok {
			topicConsumers = make(map[int32]*pconsumer, len(partitions))
			c.consumers[topic] = topicConsumers
		}
		for _, partition := range partitions {
			if existing, exists := topicConsumers[partition]; exists {
				existing.stop()
				<-existing.done
			}
			topicConsumers[partition] = newPartitionConsumer(
				cl,
				topic,
				partition,
				c.processor,
				c.logger,
				c.commitTimeout,
				c.pollCtx,
				c.workCtx,
			)
		}
	}
}

func (c *Consumer) revoked(_ context.Context, cl *kgo.Client, revoked map[string][]int32) {
	c.stopPartitionConsumers(revoked)
	cl.ResumeFetchPartitions(revoked)
}

func (c *Consumer) lost(_ context.Context, cl *kgo.Client, lost map[string][]int32) {
	c.stopPartitionConsumers(lost)
	cl.ResumeFetchPartitions(lost)
}

func (c *Consumer) stopPartitionConsumers(partitionsByTopic map[string][]int32) {
	var toStop []*pconsumer
	c.consumersMu.Lock()
	for topic, partitions := range partitionsByTopic {
		topicConsumers, ok := c.consumers[topic]
		if !ok {
			continue
		}
		for _, partition := range partitions {
			if pc, exists := topicConsumers[partition]; exists {
				delete(topicConsumers, partition)
				toStop = append(toStop, pc)
			}
		}
		if len(topicConsumers) == 0 {
			delete(c.consumers, topic)
		}
	}
	c.consumersMu.Unlock()

	for _, pc := range toStop {
		pc.stop()
	}
	for _, pc := range toStop {
		<-pc.done
	}
}

func (c *Consumer) stopAllConsumers() {
	c.consumersMu.Lock()
	toStop := make([]*pconsumer, 0, len(c.consumers))
	for topic, topicConsumers := range c.consumers {
		for _, pc := range topicConsumers {
			toStop = append(toStop, pc)
		}
		delete(c.consumers, topic)
	}
	c.consumersMu.Unlock()

	for _, pc := range toStop {
		pc.stop()
	}
	for _, pc := range toStop {
		<-pc.done
	}
}

func (c *Consumer) pollLoop(pollCtx context.Context) {
	for pollCtx.Err() == nil {
		fetches := c.client.PollFetches(pollCtx)
		if fetches.IsClientClosed() || pollCtx.Err() != nil {
			c.client.AllowRebalance()
			return
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			if c.logger != nil {
				c.logger.ErrorContext(pollCtx, "kafka fetch error",
					"topic", topic,
					"partition", partition,
					"error", err.Error(),
				)
			}
		})

		fetches.EachPartition(func(p kgo.FetchTopicPartition) {
			if len(p.Records) == 0 {
				return
			}
			c.consumersMu.Lock()
			var pc *pconsumer
			if topicConsumers, ok := c.consumers[p.Topic]; ok {
				pc = topicConsumers[p.Partition]
			}
			c.consumersMu.Unlock()
			if pc == nil {
				return
			}

			c.client.PauseFetchPartitions(map[string][]int32{p.Topic: {p.Partition}})
			select {
			case pc.recs <- p:
			case <-pc.quit:
			case <-pollCtx.Done():
			}
		})
		c.client.AllowRebalance()
	}
}

func (c *Consumer) reportLagLoop(ctx context.Context) {
	if c.metrics == nil || c.admin == nil {
		return
	}
	c.reportLagOnce(ctx)

	ticker := time.NewTicker(c.lagPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.reportLagOnce(ctx)
		}
	}
}

func (c *Consumer) reportLagOnce(ctx context.Context) {
	lagCtx, cancel := context.WithTimeout(ctx, c.commitTimeout)
	lags, err := c.admin.Lag(lagCtx, c.group)
	cancel()
	if err != nil {
		if !errors.Is(err, context.Canceled) && c.logger != nil {
			c.logger.WarnContext(ctx, "failed to fetch kafka consumer lag",
				"group", c.group,
				"error", err.Error(),
			)
		}
		return
	}
	var (
		total  int64
		hasErr bool
	)
	lags.Each(func(dl kadm.DescribedGroupLag) {
		if dl.FetchErr != nil {
			hasErr = true
			if c.logger != nil {
				c.logger.WarnContext(ctx, "failed to describe kafka consumer group lag",
					"group", c.group,
					"error", dl.FetchErr.Error(),
				)
			}
			return
		}
		total += dl.Lag.Total()
	})
	if !hasErr {
		c.metrics.SetConsumerLag(total)
	}
}
