package resources

import (
	"fmt"
	"strings"

	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	"github.com/margo/sandbox/shared-lib/quantity"
	margoStdAPI "github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
)

type l3CacheParser struct{}

var _ resourceParser = l3CacheParser{}

func cacheRequirements(constraints *margoNonStdAPI.DeviceConstraints) []margoNonStdAPI.DeploymentCacheRequirement {
	if constraints == nil || constraints.CapacityRequirements == nil || constraints.CapacityRequirements.Cache == nil {
		return nil
	}
	return *constraints.CapacityRequirements.Cache
}

func (l3CacheParser) parseResource(components []margoNonStdAPI.DeploymentProfileComponent, req *Request) error {
	var reqs []margoStdAPI.DeploymentCacheRequirement
	var exclusiveBytes int64

	for _, comp := range components {
		for _, cacheReq := range cacheRequirements(comp.DeviceConstraints) {
			size := strings.TrimSpace(cacheReq.Size)
			if size == "" {
				return fmt.Errorf("%w: missing cache size for component %q", ErrInvalidCapacity, comp.Name)
			}
			if cacheReq.Level != margoNonStdAPI.L3 {
				return fmt.Errorf("%w: component %q requests unsupported cache level %q (only l3 is supported)",
					ErrInvalidCapacity, comp.Name, cacheReq.Level,
				)
			}

			requiredBytes, err := parseBinarySizeBytes(size)
			if err != nil {
				return fmt.Errorf("%w: invalid cache size for component %q: %w", ErrInvalidCapacity, comp.Name, err)
			}

			alloc := margoNonStdAPI.DeploymentCacheRequirementAllocation(strings.ToLower(strings.TrimSpace(string(cacheReq.Allocation))))
			switch alloc {
			case margoNonStdAPI.DeploymentCacheRequirementAllocationShared:
			case margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive:
				exclusiveBytes += requiredBytes
			default:
				return fmt.Errorf("%w: component %q requests unsupported cache allocation %q (expected shared or exclusive)",
					ErrInvalidCapacity, comp.Name, cacheReq.Allocation,
				)
			}

			reqs = append(reqs, margoStdAPI.DeploymentCacheRequirement{
				Allocation: margoStdAPI.DeploymentCacheRequirementAllocation(alloc),
				Level:      margoStdAPI.DeploymentCacheRequirementLevel(cacheReq.Level),
				Size:       &size,
			})
		}
	}

	if len(reqs) > 0 {
		req.Requirements.Cache = &reqs
		req.Reserved.ExclusiveL3CacheBytes = exclusiveBytes
	}
	return nil
}

func parseBinarySizeBytes(raw string) (int64, error) {
	q, err := quantity.Parse(raw)
	if err != nil {
		return 0, err
	}
	if q.Bytes() <= 0 {
		return 0, fmt.Errorf("size must be > 0 in %q", raw)
	}
	return q.Bytes(), nil
}
