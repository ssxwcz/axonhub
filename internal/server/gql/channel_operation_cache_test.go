package gql

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"entgo.io/ent/dialect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/looplj/axonhub/internal/authz"
	"github.com/looplj/axonhub/internal/ent"
	"github.com/looplj/axonhub/internal/ent/channel"
	"github.com/looplj/axonhub/internal/objects"
)

type channelQueryCountingDriver struct {
	dialect.Driver

	channelQueries atomic.Int64
}

func (d *channelQueryCountingDriver) Query(ctx context.Context, query string, args, result any) error {
	if strings.Contains(query, "FROM `channels`") || strings.Contains(query, `FROM "channels"`) {
		d.channelQueries.Add(1)
	}
	return d.Driver.Query(ctx, query, args, result)
}

func TestChannelOperationCacheDeduplicatesResolverQueries(t *testing.T) {
	dsn := "file:channel-operation-cache?mode=memory&_fk=1"
	schemaClient, _ := newEntClientWithDB(t, dsn)
	driver := &channelQueryCountingDriver{Driver: schemaClient.Driver()}
	client := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { _ = client.Close() })

	ctx := authz.WithTestBypass(ent.NewContext(t.Context(), client))
	channelEntity, err := client.Channel.Create().
		SetName("OpenAI Channel").
		SetType(channel.TypeOpenai).
		SetStatus(channel.StatusEnabled).
		SetCredentials(objects.ChannelCredentials{APIKeys: []string{"sk-first", "sk-second"}}).
		SetSupportedModels([]string{"test-model"}).
		SetDefaultTestModel("test-model").
		Save(ctx)
	require.NoError(t, err)
	driver.channelQueries.Store(0)

	index := 2
	execution := &ent.RequestExecution{ChannelID: channelEntity.ID, ChannelAPIKeyIndex: &index}
	resolver := &requestExecutionResolver{&Resolver{client: client}}
	cachedCtx := withChannelOperationCache(ctx)

	got, err := resolver.ChannelAPIKeyIndex(cachedCtx, execution)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.Equal(t, 2, *got)

	ch, err := resolver.Channel(cachedCtx, execution)
	require.NoError(t, err)
	require.NotNil(t, ch)
	require.Equal(t, channelEntity.ID, ch.ID)
	require.Equal(t, int64(1), driver.channelQueries.Load())
}

func TestChannelOperationCachePreservesDeniedResult(t *testing.T) {
	schemaClient, _ := newEntClientWithDB(t, "file:channel-operation-cache-denied?mode=memory&_fk=1")
	client := schemaClient

	setupCtx := authz.WithTestBypass(ent.NewContext(t.Context(), client))
	channelEntity, err := client.Channel.Create().
		SetName("Private Channel").
		SetType(channel.TypeOpenai).
		SetStatus(channel.StatusEnabled).
		SetCredentials(objects.ChannelCredentials{APIKey: "test-key"}).
		SetSupportedModels([]string{"test-model"}).
		SetDefaultTestModel("test-model").
		Save(setupCtx)
	require.NoError(t, err)

	ctx := withChannelOperationCache(ent.NewContext(t.Context(), client))
	for range 2 {
		ch, err := getNilableChannel(ctx, client, channelEntity.ID)
		require.NoError(t, err)
		require.Nil(t, ch)
	}
}

func TestChannelOperationCacheDeduplicatesConcurrentLoads(t *testing.T) {
	const readers = 8
	dsn := "file:channel-operation-cache-concurrent?mode=memory&_fk=1"
	schemaClient, sqlDB := newEntClientWithDB(t, dsn)
	sqlDB.SetMaxOpenConns(readers)
	driver := &channelQueryCountingDriver{Driver: schemaClient.Driver()}
	client := ent.NewClient(ent.Driver(driver))
	t.Cleanup(func() { _ = client.Close() })

	missingChannelID := 42
	driver.channelQueries.Store(0)

	ctx := withChannelOperationCache(authz.WithTestBypass(ent.NewContext(t.Context(), client)))
	var wg sync.WaitGroup
	wg.Add(readers)
	for range readers {
		go func() {
			defer wg.Done()
			ch, loadErr := getNilableChannel(ctx, client, missingChannelID)
			assert.NoError(t, loadErr)
			assert.Nil(t, ch)
		}()
	}
	wg.Wait()
	require.Equal(t, int64(1), driver.channelQueries.Load())

	ch, err := getNilableChannel(withChannelOperationCache(ctx), client, 0)
	require.NoError(t, err)
	require.Nil(t, ch)
	require.Equal(t, int64(1), driver.channelQueries.Load())
}
