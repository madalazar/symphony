package resources

import (
	"fmt"
	"math"

	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	margoStdAPI "github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
)

type cpuParser struct{}

var _ resourceParser = cpuParser{}

func cpuRequirements(constraints *margoNonStdAPI.DeviceConstraints) []margoNonStdAPI.DeploymentCpuRequirement {
	if constraints == nil || constraints.CapacityRequirements == nil || constraints.CapacityRequirements.Cpu == nil {
		return nil
	}
	return *constraints.CapacityRequirements.Cpu
}

// parseResource validates and normalizes component-level CPU requirements:
// at most one isolated entry per component, no mixing shared and isolated in the same component,
// and fractional isolated core requests rounded up to whole cores via ceil.
func (cpuParser) parseResource(components []margoNonStdAPI.DeploymentProfileComponent, req *Request) error {
	var reqs []margoStdAPI.DeploymentCpuRequirement
	var isolatedCores float32

	for _, comp := range components {
		var isolatedCount, sharedCount int
		for _, cpu := range cpuRequirements(comp.DeviceConstraints) {
			if err := validateCoreCount(cpu.Cores); err != nil {
				return fmt.Errorf("%w: invalid cpu requirement for component %q: %w", ErrInvalidCapacity, comp.Name, err)
			}
			if cpu.Type == nil {
				return fmt.Errorf("%w: missing cpu type for component %q", ErrInvalidCapacity, comp.Name)
			}

			normalizedCores := cpu.Cores
			switch *cpu.Type {
			case margoNonStdAPI.DeploymentCpuRequirementTypeIsolated:
				if cpu.Cores == 0 {
					return fmt.Errorf("%w: isolated cpu core count must be > 0 for component %q", ErrInvalidCapacity, comp.Name)
				}
				normalizedCores = float32(math.Ceil(float64(cpu.Cores)))
				isolatedCount++
				isolatedCores += normalizedCores
			case margoNonStdAPI.DeploymentCpuRequirementTypeShared:
				sharedCount++
			default:
				return fmt.Errorf("%w: unsupported cpu type %q for component %q", ErrInvalidCapacity, *cpu.Type, comp.Name)
			}

			reqs = append(reqs, toSBICPURequirement(cpu, normalizedCores))
		}

		if isolatedCount > 1 {
			return fmt.Errorf("%w: component %q declares %d isolated cpu requirements; only one is supported", ErrInvalidCapacity, comp.Name, isolatedCount)
		}
		if isolatedCount > 0 && sharedCount > 0 {
			return fmt.Errorf("%w: component %q mixes shared and isolated cpu requirements; this combination is not supported", ErrInvalidCapacity, comp.Name)
		}
	}

	if len(reqs) > 0 {
		req.Requirements.Cpu = &reqs
		req.Reserved.IsolatedCPUCores = isolatedCores
	}
	return nil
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
