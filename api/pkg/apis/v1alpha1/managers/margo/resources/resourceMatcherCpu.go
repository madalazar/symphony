package resources

import (
	"fmt"
	"math"

	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	constraintsCommon "github.com/margo/sandbox/shared-lib/constraints/common"
	"github.com/margo/sandbox/shared-lib/constraints/engine/capacity"
	margoStdAPI "github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
)

// ValidateRequestedIsoCpuCapacity determines whether a device has enough remaining CPU
// capacity for a deployment, accounting for active isolated core allocations.
// Fractional isolated core requests are rounded up per component (ceil) and per-component
// shape rules (at most one isolated entry, no mixing shared and isolated) are enforced to
// match the device agent. Returns the reserved isolated core count or an error.
func ValidateRequestedIsoCpuCapacity(
	device *margoStdAPI.DeviceCapabilitiesManifest,
	activeAllocations []DeploymentAllocation,
	profile *margoNonStdAPI.DeploymentExecutionProfile,
) (float32, error) {
	sbiReqs, requestedIsoCores, err := resolveRequestedCPURequirements(profile)
	if err != nil || requestedIsoCores == 0 {
		return 0, err
	}

	currentlyAllocatedIsoCores, err := countAllocatedIsolatedCores(activeAllocations)
	if err != nil {
		return 0, err
	}

	if device == nil {
		return 0, fmt.Errorf("%w: insufficient isolated cpu cores: device capabilities are missing", ErrInsufficientCapacity)
	}

	ok, reason, err := capacity.New(*device).CheckEligibilityWithUsage(
		&margoStdAPI.CapacityRequirements{Cpu: &sbiReqs},
		constraintsCommon.AllocatedCapacity{IsolatedCPUCores: currentlyAllocatedIsoCores},
	)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInvalidCapacity, err)
	}
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrInsufficientCapacity, reason)
	}

	return requestedIsoCores, nil
}

// sums the isolated cores reserved by active deployments
func countAllocatedIsolatedCores(allocations []DeploymentAllocation) (float32, error) {
	var total float32
	for _, allocation := range allocations {
		if err := validateCoreCount(allocation.IsolatedCoresRequested); err != nil {
			return 0, fmt.Errorf("%w: invalid stored isolatedCoresRequested %v for deployment %q: %w",
				ErrInvalidCapacity, allocation.IsolatedCoresRequested, allocation.DeploymentID, err,
			)
		}
		total += allocation.IsolatedCoresRequested
	}

	return total, nil
}

// resolveRequestedCPURequirements resolves effective CPU requirements from a deployment profile.
// component-level cpu capacity requirements override profile-level cpu requirements:
// if any component specifies cpu requirements, only component cpu requirements are counted;
// otherwise, profile-level cpu requirements are used.
func resolveRequestedCPURequirements(profile *margoNonStdAPI.DeploymentExecutionProfile) ([]margoStdAPI.DeploymentCpuRequirement, float32, error) {
	if profile == nil {
		return nil, 0, nil
	}

	var componentReqs []margoStdAPI.DeploymentCpuRequirement
	var componentTotal float32
	hasComponentCpu := false

	for _, comp := range profile.Components {
		depComp, err := comp.AsDeploymentProfileComponent()
		if err != nil {
			return nil, 0, fmt.Errorf("%w: failed to parse deployment profile component: %w", ErrInvalidCapacity, err)
		}
		if depComp.DeviceConstraints == nil || depComp.DeviceConstraints.CapacityRequirements == nil || depComp.DeviceConstraints.CapacityRequirements.Cpu == nil {
			continue
		}

		cpus := *depComp.DeviceConstraints.CapacityRequirements.Cpu
		if len(cpus) == 0 {
			continue
		}
		hasComponentCpu = true

		reqs, isoCores, err := normalizeUnitCPURequirements(depComp.Name, cpus)
		if err != nil {
			return nil, 0, err
		}
		componentReqs = append(componentReqs, reqs...)
		componentTotal += isoCores
	}

	if hasComponentCpu {
		return componentReqs, componentTotal, nil
	}

	if profile.DeviceConstraints == nil || profile.DeviceConstraints.CapacityRequirements == nil || profile.DeviceConstraints.CapacityRequirements.Cpu == nil {
		return nil, 0, nil
	}

	return normalizeUnitCPURequirements(profileComponentName, *profile.DeviceConstraints.CapacityRequirements.Cpu)
}

// normalizeUnitCPURequirements enforces device-agent CPU shape and rounding rules for a single unit
// (component or profile fallback): at most one isolated entry, no mixing shared and isolated, and
// fractional isolated core requests rounded up to whole cores via ceil.
func normalizeUnitCPURequirements(unitName string, cpus []margoNonStdAPI.DeploymentCpuRequirement) ([]margoStdAPI.DeploymentCpuRequirement, float32, error) {
	var sbiReqs []margoStdAPI.DeploymentCpuRequirement
	var isolatedCores float32
	var isolatedCount, sharedCount int

	for _, cpu := range cpus {
		if err := validateCoreCount(cpu.Cores); err != nil {
			return nil, 0, fmt.Errorf("%w: invalid cpu requirement for %q: %w", ErrInvalidCapacity, unitName, err)
		}
		if cpu.Type == nil {
			return nil, 0, fmt.Errorf("%w: missing cpu type for %q", ErrInvalidCapacity, unitName)
		}

		normalizedCores := cpu.Cores
		switch *cpu.Type {
		case margoNonStdAPI.DeploymentCpuRequirementTypeIsolated:
			if cpu.Cores == 0 {
				return nil, 0, fmt.Errorf("%w: isolated cpu core count must be > 0 for %q", ErrInvalidCapacity, unitName)
			}
			normalizedCores = float32(math.Ceil(float64(cpu.Cores)))
			isolatedCount++
			isolatedCores += normalizedCores
		case margoNonStdAPI.DeploymentCpuRequirementTypeShared:
			sharedCount++
		default:
			return nil, 0, fmt.Errorf("%w: unsupported cpu type %q for %q", ErrInvalidCapacity, *cpu.Type, unitName)
		}

		sbiReqs = append(sbiReqs, toSBICPURequirement(cpu, normalizedCores))
	}

	if isolatedCount > 1 {
		return nil, 0, fmt.Errorf("%w: %q declares %d isolated cpu requirements; only one is supported", ErrInvalidCapacity, unitName, isolatedCount)
	}
	if isolatedCount > 0 && sharedCount > 0 {
		return nil, 0, fmt.Errorf("%w: %q mixes shared and isolated cpu requirements; this combination is not supported", ErrInvalidCapacity, unitName)
	}

	return sbiReqs, isolatedCores, nil
}

func toSBICPURequirement(src margoNonStdAPI.DeploymentCpuRequirement, cores float32) margoStdAPI.DeploymentCpuRequirement {
	dst := margoStdAPI.DeploymentCpuRequirement{
		Cores: cores,
		Name:  src.Name,
	}
	if src.Type != nil {
		t := margoStdAPI.DeploymentCpuRequirementType(*src.Type)
		dst.Type = &t
	}
	if src.Class != nil {
		c := margoStdAPI.DeploymentCpuRequirementClass(*src.Class)
		dst.Class = &c
	}
	if src.Architectures != nil {
		archs := make([]margoStdAPI.DeploymentCpuRequirementArchitectures, len(*src.Architectures))
		for i, a := range *src.Architectures {
			archs[i] = margoStdAPI.DeploymentCpuRequirementArchitectures(a)
		}
		dst.Architectures = &archs
	}
	return dst
}

// validateCoreCount ensures a core count is finite and non-negative.
func validateCoreCount(cores float32) error {
	val := float64(cores)
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return fmt.Errorf("core count must be a finite number, got %v", cores)
	}
	if cores < 0 {
		return fmt.Errorf("core count must not be negative, got %v", cores)
	}

	return nil
}
