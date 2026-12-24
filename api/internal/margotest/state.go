package margotest

import (
	"context"
	"fmt"
	"testing"

	"github.com/eclipse-symphony/symphony/coa/pkg/apis/v1alpha2/providers/states"
	"github.com/eclipse-symphony/symphony/coa/pkg/apis/v1alpha2/providers/states/memorystate"
	"github.com/stretchr/testify/require"
)

// resourceScopedMemoryStateProvider wraps MemoryStateProvider so each (namespace, resource, kind)
// metadata tuple is stored in its own partition, matching production state providers.
type resourceScopedMemoryStateProvider struct {
	*memorystate.MemoryStateProvider
}

var _ states.IStateProvider = (*resourceScopedMemoryStateProvider)(nil)

// NewResourceScopedMemoryStateProvider initializes an in-memory state provider that partitions
// entries by (namespace, resource, kind) metadata.
func NewResourceScopedMemoryStateProvider(t testing.TB) states.IStateProvider {
	t.Helper()
	baseProvider := &memorystate.MemoryStateProvider{}
	require.NoError(t, baseProvider.Init(memorystate.MemoryStateProviderConfig{}))
	return &resourceScopedMemoryStateProvider{MemoryStateProvider: baseProvider}
}

func scopeStateMetadata(meta map[string]interface{}) map[string]interface{} {
	if meta == nil {
		return nil
	}
	copied := make(map[string]interface{}, len(meta))
	for k, v := range meta {
		copied[k] = v
	}
	ns, _ := meta["namespace"].(string)
	res, _ := meta["resource"].(string)
	kind, _ := meta["kind"].(string)
	if res != "" || kind != "" {
		copied["namespace"] = fmt.Sprintf("%s/%s/%s", ns, res, kind)
	}
	return copied
}

func (p *resourceScopedMemoryStateProvider) Upsert(ctx context.Context, req states.UpsertRequest) (string, error) {
	req.Metadata = scopeStateMetadata(req.Metadata)
	return p.MemoryStateProvider.Upsert(ctx, req)
}

func (p *resourceScopedMemoryStateProvider) Delete(ctx context.Context, req states.DeleteRequest) error {
	req.Metadata = scopeStateMetadata(req.Metadata)
	return p.MemoryStateProvider.Delete(ctx, req)
}

func (p *resourceScopedMemoryStateProvider) Get(ctx context.Context, req states.GetRequest) (states.StateEntry, error) {
	req.Metadata = scopeStateMetadata(req.Metadata)
	return p.MemoryStateProvider.Get(ctx, req)
}

func (p *resourceScopedMemoryStateProvider) List(ctx context.Context, req states.ListRequest) ([]states.StateEntry, string, error) {
	req.Metadata = scopeStateMetadata(req.Metadata)
	return p.MemoryStateProvider.List(ctx, req)
}
