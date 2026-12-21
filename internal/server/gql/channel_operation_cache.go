// 职责: 在单个 GraphQL 查询操作内复用可空渠道解析结果，避免请求日志的重复渠道查询。
// 关联文件:
//
//	internal/server/gql/graphql.go
//	internal/server/gql/ent.resolvers.go
//
// 遵循的 Rules:
//
//	.agents/rules/go-general.md
//	.agents/rules/ent-graphql.md
//
// 注意事项:
//
//	缓存生命周期不超过一次查询操作；未找到和权限拒绝仍返回 nil，其他错误不缓存。
package gql

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"entgo.io/ent/privacy"

	"github.com/looplj/axonhub/internal/ent"
	"github.com/looplj/axonhub/internal/ent/channel"
)

type channelOperationCacheContextKey struct{}

type channelOperationCache struct {
	mu       sync.Mutex
	channels map[int]*ent.Channel
	loads    map[int]*channelOperationLoad
}

type channelOperationLoad struct {
	done    chan struct{}
	channel *ent.Channel
	err     error
}

func withChannelOperationCache(ctx context.Context) context.Context {
	if cache, _ := ctx.Value(channelOperationCacheContextKey{}).(*channelOperationCache); cache != nil {
		return ctx
	}

	return context.WithValue(ctx, channelOperationCacheContextKey{}, &channelOperationCache{
		channels: make(map[int]*ent.Channel),
		loads:    make(map[int]*channelOperationLoad),
	})
}

func getNilableChannel(ctx context.Context, client *ent.Client, channelID int) (*ent.Channel, error) {
	if channelID == 0 {
		return nil, nil
	}

	cache, _ := ctx.Value(channelOperationCacheContextKey{}).(*channelOperationCache)
	if cache == nil {
		return loadNilableChannel(ctx, client, channelID)
	}

	return cache.load(ctx, client, channelID)
}

func (c *channelOperationCache) load(ctx context.Context, client *ent.Client, channelID int) (*ent.Channel, error) {
	c.mu.Lock()
	if ch, ok := c.channels[channelID]; ok {
		c.mu.Unlock()
		return ch, nil
	}
	if load, ok := c.loads[channelID]; ok {
		c.mu.Unlock()
		select {
		case <-load.done:
			return load.channel, load.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	load := &channelOperationLoad{done: make(chan struct{})}
	c.loads[channelID] = load
	c.mu.Unlock()

	load.channel, load.err = loadNilableChannel(ctx, client, channelID)

	c.mu.Lock()
	if load.err == nil {
		c.channels[channelID] = load.channel
	}
	delete(c.loads, channelID)
	close(load.done)
	c.mu.Unlock()

	return load.channel, load.err
}

func loadNilableChannel(ctx context.Context, client *ent.Client, channelID int) (*ent.Channel, error) {
	ch, err := client.Channel.Query().Where(channel.ID(channelID)).First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}

		if errors.Is(err, privacy.Deny) {
			return nil, nil
		}

		return nil, fmt.Errorf("failed to load channel: %w", err)
	}

	return ch, nil
}
