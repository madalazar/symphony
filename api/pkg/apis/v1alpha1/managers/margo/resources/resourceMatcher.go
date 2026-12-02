package resources

import (
	"errors"
	"fmt"

	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	constraintsCommon "github.com/margo/sandbox/shared-lib/constraints/common"
	"github.com/margo/sandbox/shared-lib/constraints/engine/capacity"
	margoStdAPI "github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
)

var (
	// ErrInvalidCapacity indicates a malformed or invalid capacity requirement or stored value.
	ErrInvalidCapacity = errors.New("invalid capacity requirement")
	// ErrInsufficientCapacity indicates the target device does not support or lacks sufficient capacity.
	ErrInsufficientCapacity = errors.New("insufficient device capacity")
)

// Request holds a deployment's normalized capacity requirements and the capacity it reserves.
type Request struct {
	Requirements margoStdAPI.CapacityRequirements
	Reserved     constraintsCommon.AllocatedCapacity
}

// AreRequirementsEmpty reports whether the request declares no CPU or L3 cache requirements.
func (r Request) AreRequirementsEmpty() bool {
	return r.Requirements.Cpu == nil && r.Requirements.Cache == nil
}

type resourceParser interface {
	parseResource(components []margoNonStdAPI.DeploymentProfileComponent, req *Request) error
}

// ResourceMatcher parses deployment resource requests and checks device capacity
// across its registered resource parsers.
type ResourceMatcher struct {
	parsers []resourceParser
}

// NewResourceMatcher returns a ResourceMatcher configured with the CPU and L3 cache parsers.
func NewResourceMatcher() *ResourceMatcher {
	return &ResourceMatcher{
		parsers: []resourceParser{
			cpuParser{},
			l3CacheParser{},
		},
	}
}

// ParseRequest decodes a deployment profile once and resolves capacity requirements
// across all registered resource parsers.
//
// Only component-level DeviceConstraints are evaluated; profile-level DeviceConstraints
// are intentionally ignored to match the device agent's extractComponentCapacityRequirements
// behavior in sandbox, which allocates CPU/cache solely from component-level constraints.
func (m *ResourceMatcher) ParseRequest(profile *margoNonStdAPI.DeploymentExecutionProfile) (Request, error) {
	if profile == nil {
		return Request{}, nil
	}

	components, err := decodeComponents(profile)
	if err != nil {
		return Request{}, err
	}
	if len(components) == 0 {
		return Request{}, nil
	}

	var req Request
	for _, parser := range m.parsers {
		if err := parser.parseResource(components, &req); err != nil {
			return Request{}, err
		}
	}

	return req, nil
}

// CheckCapacity verifies that the target device supports and has sufficient remaining
// capacity for req, accounting for capacity already reserved by active deployments.
func (m *ResourceMatcher) CheckCapacity(device *margoStdAPI.DeviceCapabilitiesManifest, req Request,
	reserved constraintsCommon.AllocatedCapacity,
) error {
	if req.AreRequirementsEmpty() {
		return nil
	}
	if device == nil {
		return fmt.Errorf("%w: device capabilities are missing", ErrInsufficientCapacity)
	}

	ok, reason, err := capacity.New(*device).CheckEligibilityWithUsage(&req.Requirements, reserved)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidCapacity, err)
	}
	if !ok {
		return fmt.Errorf("%w: %s", ErrInsufficientCapacity, reason)
	}

	return nil
}

func decodeComponents(profile *margoNonStdAPI.DeploymentExecutionProfile) ([]margoNonStdAPI.DeploymentProfileComponent, error) {
	components := make([]margoNonStdAPI.DeploymentProfileComponent, 0, len(profile.Components))
	for _, comp := range profile.Components {
		depComp, err := comp.AsDeploymentProfileComponent()
		if err != nil {
			return nil, fmt.Errorf("%w: failed to parse deployment profile component: %w", ErrInvalidCapacity, err)
		}
		if depComp.DeviceConstraints == nil {
			continue
		}
		components = append(components, depComp)
	}
	return components, nil
}
