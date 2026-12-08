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
	lagPollInterval     = 10 * time.Second
	commitTimeout       = 5 * time.Second
	maxPartitionWorkers = 8
)

type Consumer struct {
	client    *kgo.Client
	admin     *kadm.Client
	group     string
	topic     string
	processor *Processor
	logger    logger
	metrics   metrics

	startOnce  sync.Once
	cancelPoll context.CancelFunc
	cancelWork context.CancelFunc
	done       chan struct{}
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

	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create kafka consumer client: %w", err)
	}

	return &Consumer{
		client:    client,
		admin:     kadm.NewClient(client),
		group:     group,
		topic:     topic,
		processor: processor,
		logger:    log,
		metrics:   m,
	}, nil
}

func (c *Consumer) Start(ctx context.Context) {
	c.startOnce.Do(func() {
		pollCtx, cancelPoll := context.WithCancel(ctx)
		workCtx, cancelWork := context.WithCancel(context.WithoutCancel(ctx))
		c.cancelPoll = cancelPoll
		c.cancelWork = cancelWork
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
				c.reportLagLoop(pollCtx)
			}()

			c.pollLoop(pollCtx, workCtx)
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
	if c.done != nil {
		select {
		case <-c.done:
		case <-ctx.Done():
			if c.cancelWork != nil {
				c.cancelWork()
			}
			return ctx.Err()
		}
	}
	c.client.Close()
	if c.logger != nil {
		c.logger.InfoContext(ctx, "kafka commands consumer stopped",
			"group", c.group,
			"topic", c.topic,
		)
	}
	return nil
}

func (c *Consumer) pollLoop(pollCtx, workCtx context.Context) {
	sem := make(chan struct{}, maxPartitionWorkers)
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

		var (
			wg       sync.WaitGroup
			rewindMu sync.Mutex
			rewind   map[string]map[int32]kgo.EpochOffset
		)
		fetches.EachPartition(func(p kgo.FetchTopicPartition) {
			if len(p.Records) == 0 {
				return
			}
			records := p.Records
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				if failed := c.processPartition(workCtx, records); failed != nil {
					rewindMu.Lock()
					if rewind == nil {
						rewind = make(map[string]map[int32]kgo.EpochOffset)
					}
					if rewind[failed.Topic] == nil {
						rewind[failed.Topic] = make(map[int32]kgo.EpochOffset)
					}
					rewind[failed.Topic][failed.Partition] = kgo.EpochOffset{
						Epoch:  failed.LeaderEpoch,
						Offset: failed.Offset,
					}
					rewindMu.Unlock()
				}
			}()
		})
		wg.Wait()
		if len(rewind) > 0 {
			c.client.SetOffsets(rewind)
		}
		c.client.AllowRebalance()
	}
}

func (c *Consumer) processPartition(ctx context.Context, records []*kgo.Record) *kgo.Record {
	for _, rec := range records {
		if ctx.Err() != nil {
			return rec
		}
		if err := c.processor.Process(ctx, rec); err != nil {
			return rec
		}
		commitCtx, cancel := context.WithTimeout(ctx, commitTimeout)
		err := c.client.CommitRecords(commitCtx, rec)
		cancel()
		if err != nil {
			if c.logger != nil {
				c.logger.ErrorContext(ctx, "failed to commit kafka offset",
					"topic", rec.Topic,
					"partition", rec.Partition,
					"offset", rec.Offset,
					"error", err.Error(),
				)
			}
			return rec
		}
	}
	return nil
}

func (c *Consumer) reportLagLoop(ctx context.Context) {
	if c.metrics == nil || c.admin == nil {
		return
	}
	c.reportLagOnce(ctx)

	ticker := time.NewTicker(lagPollInterval)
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
	lagCtx, cancel := context.WithTimeout(ctx, commitTimeout)
	lags, err := c.admin.Lag(lagCtx, c.group)
	cancel()
	if err != nil {
		return
	}
	var total int64
	lags.Each(func(dl kadm.DescribedGroupLag) {
		if dl.FetchErr == nil {
			total += dl.Lag.Total()
		}
	})
	c.metrics.SetConsumerLag(total)
}
