package redishealth

import (
	"context"

	"github.com/redis/go-redis/v9"
)

type Pinger struct {
	client *redis.Client
}

func New(addr string) *Pinger {
	return &Pinger{client: redis.NewClient(&redis.Options{
		Addr:                  addr,
		ContextTimeoutEnabled: true,
	})}
}

func (p *Pinger) Ping(ctx context.Context) error {
	return p.client.Ping(ctx).Err()
}

func (p *Pinger) Close() error {
	return p.client.Close()
}
