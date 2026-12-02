package resources

import (
	"errors"
	"fmt"
	"math"
	"strings"

	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	constraintsCommon "github.com/margo/sandbox/shared-lib/constraints/common"
	"github.com/margo/sandbox/shared-lib/constraints/engine/capacity"
	"github.com/margo/sandbox/shared-lib/quantity"
	margoStdAPI "github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
)

var (
	// ErrInvalidCapacity indicates a malformed or invalid capacity requirement or stored value.
	ErrInvalidCapacity = errors.New("invalid capacity requirement")
	// ErrInsufficientCapacity indicates the target device does not support or lacks sufficient capacity.
	ErrInsufficientCapacity = errors.New("insufficient device capacity")
)

// DeploymentAllocation holds the computed resource reservations of an active deployment.
type DeploymentAllocation struct {
	DeploymentID                   string
	IsolatedCoresRequested         float32
	ExclusiveL3CacheBytesRequested int64
}

const profileComponentName = "<profile>"

// ComputeDeploymentAllocation computes both isolated CPU cores and exclusive L3 cache bytes
// reserved by a deployment profile in a single pass over its components (unmarshaling each
// component union only once).
func ComputeDeploymentAllocation(deploymentID string, profile *margoNonStdAPI.DeploymentExecutionProfile) (DeploymentAllocation, error) {
	alloc := DeploymentAllocation{DeploymentID: deploymentID}
	if profile == nil {
		return alloc, nil
	}

	var compIsolatedCores float32
	var hasComponentCPU bool
	var compExclusiveCache int64
	var hasComponentCache bool

	for _, comp := range profile.Components {
		depComp, err := comp.AsDeploymentProfileComponent()
		if err != nil {
			return DeploymentAllocation{}, fmt.Errorf("%w: failed to parse deployment profile component: %w", ErrInvalidCapacity, err)
		}
		if depComp.DeviceConstraints == nil || depComp.DeviceConstraints.CapacityRequirements == nil {
			continue
		}

		if cpus := depComp.DeviceConstraints.CapacityRequirements.Cpu; cpus != nil && len(*cpus) > 0 {
			hasComponentCPU = true
			_, isoCores, err := normalizeUnitCPURequirements(depComp.Name, *cpus)
			if err != nil {
				return DeploymentAllocation{}, err
			}
			compIsolatedCores += isoCores
		}

		reqs, _, exclusiveBytes, err := processL3CacheRequirements(depComp.Name, depComp.DeviceConstraints)
		if err != nil {
			return DeploymentAllocation{}, err
		}
		if len(reqs) > 0 {
			hasComponentCache = true
			compExclusiveCache, err = checkedAddInt64(compExclusiveCache, exclusiveBytes)
			if err != nil {
				return DeploymentAllocation{}, fmt.Errorf("%w: total exclusive cache overflows int64", ErrInvalidCapacity)
			}
		}
	}

	if hasComponentCPU {
		alloc.IsolatedCoresRequested = compIsolatedCores
	} else if profile.DeviceConstraints != nil && profile.DeviceConstraints.CapacityRequirements != nil && profile.DeviceConstraints.CapacityRequirements.Cpu != nil {
		_, isoCores, err := normalizeUnitCPURequirements(profileComponentName, *profile.DeviceConstraints.CapacityRequirements.Cpu)
		if err != nil {
			return DeploymentAllocation{}, err
		}
		alloc.IsolatedCoresRequested = isoCores
	}

	if hasComponentCache {
		alloc.ExclusiveL3CacheBytesRequested = compExclusiveCache
	} else {
		_, _, exclusiveBytes, err := processL3CacheRequirements(profileComponentName, profile.DeviceConstraints)
		if err != nil {
			return DeploymentAllocation{}, err
		}
		alloc.ExclusiveL3CacheBytesRequested = exclusiveBytes
	}

	return alloc, nil
}

// ValidateRequestedL3CacheCapacity validates whether a device supports and has sufficient
// L3 cache capacity for the deployment, returning the requested exclusive L3 cache in bytes.
func ValidateRequestedL3CacheCapacity(
	deviceCapabilities *margoStdAPI.DeviceCapabilitiesManifest,
	activeAllocations []DeploymentAllocation,
	profile *margoNonStdAPI.DeploymentExecutionProfile,
) (int64, error) {
	sbiCacheReqs, _, exclusiveL3Bytes, err := resolveRequestedL3CacheRequirements(profile)
	if err != nil || len(sbiCacheReqs) == 0 {
		return 0, err
	}

	allocatedExclusiveL3Bytes, err := computeAllocatedExclusiveL3Bytes(activeAllocations)
	if err != nil {
		return 0, err
	}

	if deviceCapabilities == nil {
		return 0, fmt.Errorf("%w: deployment requests cache but device has no l3 cache capability", ErrInsufficientCapacity)
	}

	ok, reason, err := capacity.New(*deviceCapabilities).CheckEligibilityWithUsage(
		&margoStdAPI.CapacityRequirements{Cache: &sbiCacheReqs},
		constraintsCommon.AllocatedCapacity{ExclusiveL3CacheBytes: allocatedExclusiveL3Bytes},
	)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidCapacity, err)
	}
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrInsufficientCapacity, reason)
	}

	return exclusiveL3Bytes, nil
}

// resolveRequestedL3CacheRequirements resolves effective L3 cache requirements from a deployment profile.
// component-level capacity requirements override profile-level requirements:
// if any component specifies l3 cache requirements, only component requirements
// are used; otherwise, profile-level requirements are used as a fallback
func resolveRequestedL3CacheRequirements(profile *margoNonStdAPI.DeploymentExecutionProfile) ([]margoStdAPI.DeploymentCacheRequirement, int64, int64, error) {
	if profile == nil {
		return nil, 0, 0, nil
	}

	var componentReqs []margoStdAPI.DeploymentCacheRequirement
	var totalSharedBytes, totalExclusiveBytes int64
	for _, component := range profile.Components {
		depComp, err := component.AsDeploymentProfileComponent()
		if err != nil {
			return nil, 0, 0, fmt.Errorf("%w: failed to parse deployment profile component: %w", ErrInvalidCapacity, err)
		}
		reqs, compSharedBytes, compExclusiveBytes, err := processL3CacheRequirements(depComp.Name, depComp.DeviceConstraints)
		if err != nil {
			return nil, 0, 0, err
		}
		componentReqs = append(componentReqs, reqs...)
		if compSharedBytes > totalSharedBytes {
			totalSharedBytes = compSharedBytes
		}
		totalExclusiveBytes, err = checkedAddInt64(totalExclusiveBytes, compExclusiveBytes)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("%w: total exclusive cache overflows int64", ErrInvalidCapacity)
		}
	}

	if len(componentReqs) > 0 {
		return componentReqs, totalSharedBytes, totalExclusiveBytes, nil
	}

	return processL3CacheRequirements(profileComponentName, profile.DeviceConstraints)
}

func processL3CacheRequirements(componentName string, constraints *margoNonStdAPI.DeviceConstraints) ([]margoStdAPI.DeploymentCacheRequirement, int64, int64, error) {
	if constraints == nil || constraints.CapacityRequirements == nil || constraints.CapacityRequirements.Cache == nil {
		return nil, 0, 0, nil
	}

	var sbiReqs []margoStdAPI.DeploymentCacheRequirement
	var sharedBytes, exclusiveBytes int64
	for _, cacheReq := range *constraints.CapacityRequirements.Cache {
		if strings.TrimSpace(cacheReq.Size) == "" {
			return nil, 0, 0, fmt.Errorf("%w: missing cache size for component %q", ErrInvalidCapacity, componentName)
		}
		if cacheReq.Level != margoNonStdAPI.L3 {
			return nil, 0, 0, fmt.Errorf("%w: component %q requests unsupported cache level %q (only l3 is supported)",
				ErrInvalidCapacity, componentName, cacheReq.Level,
			)
		}

		requiredBytes, err := parseBinarySizeBytes(cacheReq.Size)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("%w: invalid cache size for component %q: %w",
				ErrInvalidCapacity, componentName, err,
			)
		}

		alloc := normalizeCacheAllocation(cacheReq.Allocation)
		switch alloc {
		case margoNonStdAPI.DeploymentCacheRequirementAllocationShared:
			if requiredBytes > sharedBytes {
				sharedBytes = requiredBytes
			}
		case margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive:
			exclusiveBytes, err = checkedAddInt64(exclusiveBytes, requiredBytes)
			if err != nil {
				return nil, 0, 0, fmt.Errorf("%w: exclusive cache overflows int64 for component %q", ErrInvalidCapacity, componentName)
			}
		default:
			return nil, 0, 0, fmt.Errorf("%w: component %q requests unsupported cache allocation %q (expected shared or exclusive)",
				ErrInvalidCapacity, componentName, cacheReq.Allocation,
			)
		}

		size := strings.TrimSpace(cacheReq.Size)
		sbiReqs = append(sbiReqs, margoStdAPI.DeploymentCacheRequirement{
			Allocation: margoStdAPI.DeploymentCacheRequirementAllocation(alloc),
			Level:      margoStdAPI.DeploymentCacheRequirementLevel(cacheReq.Level),
			Size:       &size,
		})
	}
	return sbiReqs, sharedBytes, exclusiveBytes, nil
}

func computeAllocatedExclusiveL3Bytes(allocations []DeploymentAllocation) (int64, error) {
	var total int64
	for _, alloc := range allocations {
		if alloc.ExclusiveL3CacheBytesRequested < 0 {
			return 0, fmt.Errorf("%w: invalid stored exclusive l3 cache bytes %d for deployment %q",
				ErrInvalidCapacity, alloc.ExclusiveL3CacheBytesRequested, alloc.DeploymentID,
			)
		}
		var err error
		total, err = checkedAddInt64(total, alloc.ExclusiveL3CacheBytesRequested)
		if err != nil {
			return 0, fmt.Errorf("%w: allocated exclusive l3 cache overflows int64", ErrInvalidCapacity)
		}
	}

	return total, nil
}

func checkedAddInt64(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, fmt.Errorf("int64 overflow")
	}
	return a + b, nil
}

func normalizeCacheAllocation(allocation margoNonStdAPI.DeploymentCacheRequirementAllocation) margoNonStdAPI.DeploymentCacheRequirementAllocation {
	return margoNonStdAPI.DeploymentCacheRequirementAllocation(strings.ToLower(strings.TrimSpace(string(allocation))))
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
