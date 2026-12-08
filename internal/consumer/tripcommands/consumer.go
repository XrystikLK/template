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

const (
	lagPollInterval    = 10 * time.Second
	commitTimeout      = 5 * time.Second
	partitionQueueSize = 64
)

type partitionWorker struct {
	ch   chan *kgo.Record
	done chan struct{}
}

type Consumer struct {
	client    *kgo.Client
	admin     *kadm.Client
	group     string
	processor *Processor
	logger    logger
	metrics   metrics

	startOnce sync.Once
	cancel    context.CancelFunc
	done      chan struct{}

	mu      sync.Mutex
	workers map[string]*partitionWorker
}

func NewConsumer(
	brokers []string,
	group string,
	topic string,
	processor *Processor,
	log logger,
	m metrics,
) (*Consumer, error) {
	if len(brokers) == 0 {
		return nil, errors.New("kafka brokers list cannot be empty")
	}

	c := &Consumer{
		group:     group,
		processor: processor,
		logger:    log,
		metrics:   m,
		workers:   make(map[string]*partitionWorker),
	}

	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(),
		kgo.OnPartitionsRevoked(c.onPartitionsRevoked),
		kgo.OnPartitionsLost(c.onPartitionsRevoked),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create kafka consumer client: %w", err)
	}

	c.client = client
	c.admin = kadm.NewClient(client)
	return c, nil
}

func (c *Consumer) Start(ctx context.Context) {
	c.startOnce.Do(func() {
		runCtx, cancel := context.WithCancel(ctx)
		c.cancel = cancel
		c.done = make(chan struct{})

		go func() {
			defer close(c.done)
			var bgWG sync.WaitGroup
			bgWG.Add(1)
			go func() {
				defer bgWG.Done()
				c.reportLagLoop(runCtx)
			}()

			c.pollLoop(runCtx)
			c.stopAllWorkers()
			bgWG.Wait()
		}()
	})
}

func (c *Consumer) Shutdown(ctx context.Context) error {
	c.startOnce.Do(func() {})
	if c.cancel != nil {
		c.cancel()
	}
	if c.done != nil {
		select {
		case <-c.done:
		case <-ctx.Done():
			c.client.Close()
			return ctx.Err()
		}
	}
	c.client.Close()
	return nil
}

func (c *Consumer) pollLoop(ctx context.Context) {
	for ctx.Err() == nil {
		fetches := c.client.PollFetches(ctx)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			return
		}
		fetches.EachError(func(topic string, partition int32, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			if c.logger != nil {
				c.logger.ErrorContext(ctx, "kafka fetch error",
					"topic", topic,
					"partition", partition,
					"error", err.Error(),
				)
			}
		})

		fetches.EachPartition(func(p kgo.FetchTopicPartition) {
			w := c.getOrStartWorker(partitionKey(p.Topic, p.Partition))
			for _, rec := range p.Records {
				select {
				case w.ch <- rec:
				case <-ctx.Done():
					return
				}
			}
		})
	}
}

func partitionKey(topic string, partition int32) string {
	return fmt.Sprintf("%s:%d", topic, partition)
}

func (c *Consumer) getOrStartWorker(tp string) *partitionWorker {
	c.mu.Lock()
	defer c.mu.Unlock()
	if w, ok := c.workers[tp]; ok {
		return w
	}
	w := &partitionWorker{
		ch:   make(chan *kgo.Record, partitionQueueSize),
		done: make(chan struct{}),
	}
	c.workers[tp] = w
	go c.runPartitionWorker(w)
	return w
}

func (c *Consumer) runPartitionWorker(w *partitionWorker) {
	defer close(w.done)
	for rec := range w.ch {
		procCtx := context.Background()
		if err := c.processor.Process(procCtx, rec); err != nil {
			continue
		}
		commitCtx, cancel := context.WithTimeout(procCtx, commitTimeout)
		if err := c.client.CommitRecords(commitCtx, rec); err != nil && c.logger != nil {
			c.logger.ErrorContext(commitCtx, "failed to commit kafka offset",
				"topic", rec.Topic,
				"partition", rec.Partition,
				"offset", rec.Offset,
				"error", err.Error(),
			)
		}
		cancel()
	}
}

func (c *Consumer) onPartitionsRevoked(_ context.Context, _ *kgo.Client, revoked map[string][]int32) {
	var toWait []*partitionWorker
	c.mu.Lock()
	for topic, partitions := range revoked {
		for _, part := range partitions {
			tp := partitionKey(topic, part)
			if w, ok := c.workers[tp]; ok {
				close(w.ch)
				delete(c.workers, tp)
				toWait = append(toWait, w)
			}
		}
	}
	c.mu.Unlock()

	for _, w := range toWait {
		<-w.done
	}
}

func (c *Consumer) stopAllWorkers() {
	c.mu.Lock()
	toWait := make([]*partitionWorker, 0, len(c.workers))
	for tp, w := range c.workers {
		close(w.ch)
		delete(c.workers, tp)
		toWait = append(toWait, w)
	}
	c.mu.Unlock()

	for _, w := range toWait {
		<-w.done
	}
}

func (c *Consumer) reportLagLoop(ctx context.Context) {
	if c.metrics == nil || c.admin == nil {
		return
	}
	ticker := time.NewTicker(lagPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			lagCtx, cancel := context.WithTimeout(ctx, commitTimeout)
			lags, err := c.admin.Lag(lagCtx, c.group)
			cancel()
			if err != nil {
				continue
			}
			var total int64
			lags.Each(func(dl kadm.DescribedGroupLag) {
				if dl.FetchErr == nil {
					total += dl.Lag.Total()
				}
			})
			c.metrics.SetConsumerLag(total)
		}
	}
}
