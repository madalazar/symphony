package margo

import (
	"context"
	"errors"
	"testing"

	"github.com/eclipse-symphony/symphony/api/pkg/apis/v1alpha1/managers/margo/resourcematcher"
	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	p "github.com/margo/sandbox/shared-lib/pointers"
	"github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type syntheticComponentSpec struct {
	name        string
	constraints *margoNonStdAPI.DeviceConstraints
}

func makeCPUReq(cores float32, cpuType margoNonStdAPI.DeploymentCpuRequirementType) margoNonStdAPI.DeploymentCpuRequirement {
	return margoNonStdAPI.DeploymentCpuRequirement{
		Cores: cores,
		Type:  &cpuType,
	}
}

func makeCacheReq(
	level margoNonStdAPI.DeploymentCacheRequirementLevel,
	allocation margoNonStdAPI.DeploymentCacheRequirementAllocation,
	size string,
) margoNonStdAPI.DeploymentCacheRequirement {
	return margoNonStdAPI.DeploymentCacheRequirement{
		Level:      level,
		Allocation: allocation,
		Size:       size,
	}
}

func makeDeviceConstraints(
	cpus []margoNonStdAPI.DeploymentCpuRequirement,
	caches []margoNonStdAPI.DeploymentCacheRequirement,
) *margoNonStdAPI.DeviceConstraints {
	capReq := &margoNonStdAPI.CapacityRequirements{}
	if len(cpus) > 0 {
		cpuCopy := append([]margoNonStdAPI.DeploymentCpuRequirement(nil), cpus...)
		capReq.Cpu = &cpuCopy
	}
	if len(caches) > 0 {
		cacheCopy := append([]margoNonStdAPI.DeploymentCacheRequirement(nil), caches...)
		capReq.Cache = &cacheCopy
	}
	return &margoNonStdAPI.DeviceConstraints{
		CapacityRequirements: capReq,
	}
}

// buildResourceMatcherTestDevice creates an onboardable Helm device with explicit isolated/shared CPU
// and optional L3 cache capabilities for deterministic resourcematcher enforcement tests.
func buildResourceMatcherTestDevice(
	deviceID string,
	isolatedCores float32,
	sharedCores float32,
	l3Size string,
	l3AllocTypes []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes,
) *sbi.DeviceCapabilitiesManifest {
	dev := buildRTTestDevice(deviceID, "Industrial Edge", "RT-Enforcement-Node", "SN-ENF-001")
	if isolatedCores > 0 {
		withRTTestCPU(
			dev,
			sbi.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
			sbi.DeviceCapabilitiesManifestPropertiesCpusClassPerformance,
			sbi.DeviceCapabilitiesManifestPropertiesCpusTypeIsolated,
			isolatedCores,
			3000.0,
			4800.0,
		)
	}
	if sharedCores > 0 {
		withRTTestCPU(
			dev,
			sbi.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
			sbi.DeviceCapabilitiesManifestPropertiesCpusClassEfficiency,
			sbi.DeviceCapabilitiesManifestPropertiesCpusTypeShared,
			sharedCores,
			2400.0,
			3600.0,
		)
	}
	if l3Size != "" {
		withRTTestCache(
			dev,
			sbi.DeviceCapabilitiesManifestPropertiesCacheLevelL3,
			l3AllocTypes,
			l3Size,
		)
	}
	withRTTestMemory(dev, "16Gi", nil)
	dev.Properties.Storage = p.Ptr("64Gi")
	dev.Properties.SupportedDeploymentTypes = &[]sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes{
		sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm,
	}
	dev.Properties.SupportedRuntimes = &[]sbi.DeviceCapabilitiesManifestPropertiesSupportedRuntimes{
		sbi.DeviceCapabilitiesManifestPropertiesSupportedRuntimesOci,
	}
	return dev
}

// buildSyntheticDeployment builds a matching ApplicationPackage and ApplicationDeploymentManifestRequest
// with the specified profile-level and component-level DeviceConstraints.
func buildSyntheticDeployment(
	t *testing.T,
	deploymentName string,
	deviceID string,
	profileConstraints *margoNonStdAPI.DeviceConstraints,
	components []syntheticComponentSpec,
) (ApplicationPackage, margoNonStdAPI.ApplicationDeploymentManifestRequest) {
	t.Helper()

	if len(components) == 0 {
		components = []syntheticComponentSpec{{name: "worker"}}
	}

	appComps := make([]margoNonStdAPI.AppDeploymentProfile_Components_Item, len(components))
	reqComps := make([]margoNonStdAPI.DeploymentExecutionProfile_Components_Item, len(components))

	for i, c := range components {
		appComp := margoNonStdAPI.ApplicationDeploymentProfileComponent{
			Name:              c.name,
			DeviceConstraints: c.constraints,
		}
		appComp.Properties.Repository = "oci://registry.example.com/charts/" + c.name
		appComp.Properties.Revision = "1.0.0"
		require.NoError(t, appComps[i].FromApplicationDeploymentProfileComponent(appComp))

		reqComp := margoNonStdAPI.DeploymentProfileComponent{
			Name:              c.name,
			DeviceConstraints: c.constraints,
		}
		reqComp.Properties.Repository = "oci://registry.example.com/charts/" + c.name
		reqComp.Properties.Revision = "1.0.0"
		require.NoError(t, reqComps[i].FromDeploymentProfileComponent(reqComp))
	}

	pkgID := "org.margo.test." + deploymentName
	appDesc := &margoNonStdAPI.AppDescription{
		ApiVersion: "application.margo.org/v1-alpha1",
		Id:         p.Ptr(pkgID),
		Metadata: margoNonStdAPI.AppDescriptionMetadata{
			Name:    deploymentName + "-pkg",
			Version: "1.0.0",
		},
		DeploymentProfiles: []margoNonStdAPI.AppDeploymentProfile{
			{
				Type:              margoNonStdAPI.AppDeploymentProfileTypeHelm,
				Components:        appComps,
				DeviceConstraints: profileConstraints,
			},
		},
	}

	appPkg := ApplicationPackage{
		Package: margoNonStdAPI.ApplicationPackageManifestResp{
			Id: p.Ptr(pkgID),
			Metadata: margoNonStdAPI.Metadata{
				Name: appDesc.Metadata.Name,
			},
			Spec: margoNonStdAPI.ApplicationPackageSpec{
				SourceType: margoNonStdAPI.OCIREPO,
			},
		},
		Description: appDesc,
	}

	req := margoNonStdAPI.ApplicationDeploymentManifestRequest{}
	req.Metadata.Name = deploymentName
	req.Spec = margoNonStdAPI.ApplicationDeploymentSpec{
		AppPackageRef: struct {
			Id string `json:"id"`
		}{Id: pkgID},
		DeviceRef: &margoNonStdAPI.ApplicationDeploymentSpec_DeviceRef{
			Id: p.Ptr(deviceID),
		},
		DeploymentProfile: margoNonStdAPI.DeploymentExecutionProfile{
			Type:              margoNonStdAPI.DeploymentExecutionProfileTypeHelm,
			Components:        reqComps,
			DeviceConstraints: profileConstraints,
		},
	}

	return appPkg, req
}

func registerTestDevice(t *testing.T, ctx context.Context, db *MargoDatabase, dev *sbi.DeviceCapabilitiesManifest) {
	t.Helper()
	require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
		TargetId:         dev.Properties.Id,
		TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/" + dev.Properties.Id,
		OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
		Capabilities:     dev,
	}))
}

func TestCreateDeployment_ResourceMatcher_RejectsInvalidCacheRequirements(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name               string
		profileConstraints *margoNonStdAPI.DeviceConstraints
		components         []syntheticComponentSpec
		wantErrSubstring   string
	}{
		{
			name: "unsupported cache level L1d at component level",
			components: []syntheticComponentSpec{
				{
					name: "rt-worker",
					constraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
						makeCacheReq(margoNonStdAPI.L1d, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "64Ki"),
					}),
				},
			},
			wantErrSubstring: `component "rt-worker" requests unsupported cache level "L1d" (only l3 is supported)`,
		},
		{
			name: "unsupported cache level L1i at component level",
			components: []syntheticComponentSpec{
				{
					name: "rt-worker",
					constraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
						makeCacheReq(margoNonStdAPI.L1i, margoNonStdAPI.DeploymentCacheRequirementAllocationShared, "64Ki"),
					}),
				},
			},
			wantErrSubstring: `component "rt-worker" requests unsupported cache level "L1i" (only l3 is supported)`,
		},
		{
			name: "unsupported cache level L2 at profile level",
			profileConstraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
				makeCacheReq(margoNonStdAPI.L2, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "512Ki"),
			}),
			components:       []syntheticComponentSpec{{name: "rt-worker"}},
			wantErrSubstring: `deployment profile requests unsupported cache level "L2" (only l3 is supported)`,
		},
		{
			name: "missing empty cache size",
			components: []syntheticComponentSpec{
				{
					name: "rt-worker",
					constraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
						makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, ""),
					}),
				},
			},
			wantErrSubstring: `missing cache size for component "rt-worker"`,
		},
		{
			name: "whitespace-only cache size",
			components: []syntheticComponentSpec{
				{
					name: "rt-worker",
					constraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
						makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationShared, "   "),
					}),
				},
			},
			wantErrSubstring: `missing cache size for component "rt-worker"`,
		},
		{
			name: "zero cache size",
			components: []syntheticComponentSpec{
				{
					name: "rt-worker",
					constraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
						makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "0Mi"),
					}),
				},
			},
			wantErrSubstring: `invalid cache size for component "rt-worker": size must be > 0 in "0Mi"`,
		},
		{
			name: "negative cache size",
			components: []syntheticComponentSpec{
				{
					name: "rt-worker",
					constraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
						makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "-4Mi"),
					}),
				},
			},
			wantErrSubstring: `invalid cache size for component "rt-worker"`,
		},
		{
			name: "invalid non-IEC cache size unit",
			profileConstraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
				makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "8MiB"),
			}),
			components:       []syntheticComponentSpec{{name: "rt-worker"}},
			wantErrSubstring: `invalid cache size for deployment profile`,
		},
		{
			name: "empty cache allocation type",
			components: []syntheticComponentSpec{
				{
					name: "rt-worker",
					constraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
						makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocation(""), "4Mi"),
					}),
				},
			},
			wantErrSubstring: `component "rt-worker" requests unsupported cache allocation "" (expected shared or exclusive)`,
		},
		{
			name: "invalid cache allocation type",
			profileConstraints: makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
				makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocation("dedicated"), "4Mi"),
			}),
			components:       []syntheticComponentSpec{{name: "rt-worker"}},
			wantErrSubstring: `deployment profile requests unsupported cache allocation "dedicated" (expected shared or exclusive)`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deployMgr, _, db := setupTestMargoEnvironment(t, "rm-invalid-cache")
			deviceID := "rt-device-invalid-cache"
			dev := buildResourceMatcherTestDevice(deviceID, 4.0, 4.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
				sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
				sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
			})
			registerTestDevice(t, ctx, db, dev)

			appPkg, req := buildSyntheticDeployment(t, "invalid-cache-dep", deviceID, tc.profileConstraints, tc.components)
			resp, err := deployMgr.CreateDeployment(ctx, req, appPkg)
			require.Error(t, err)
			assert.Nil(t, resp)
			assert.True(t, errors.Is(err, resourcematcher.ErrInvalidCapacity), "expected ErrInvalidCapacity, got: %v", err)
			assert.Contains(t, err.Error(), "resource matching failed for device "+deviceID)
			assert.Contains(t, err.Error(), tc.wantErrSubstring)

			stored, listErr := db.GetDeploymentsByDevice(ctx, deviceID)
			require.NoError(t, listErr)
			assert.Empty(t, stored, "invalid deployment must not be persisted")
		})
	}
}

func TestCreateDeployment_ResourceMatcher_RejectsInvalidCPUAndUnsupportedDeviceCapabilities(t *testing.T) {
	ctx := context.Background()

	t.Run("rejects zero and negative CPU cores and unsupported CPU type with ErrInvalidCapacity", func(t *testing.T) {
		invalidCPUCases := []struct {
			name             string
			cpuReq           margoNonStdAPI.DeploymentCpuRequirement
			wantErrSubstring string
		}{
			{
				name:             "zero cores",
				cpuReq:           makeCPUReq(0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated),
				wantErrSubstring: `invalid cpu requirement for component "rt-worker"`,
			},
			{
				name:             "negative cores",
				cpuReq:           makeCPUReq(-2, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated),
				wantErrSubstring: `invalid cpu requirement for component "rt-worker"`,
			},
			{
				name:             "unsupported cpu type",
				cpuReq:           makeCPUReq(1, margoNonStdAPI.DeploymentCpuRequirementType("pinned")),
				wantErrSubstring: `unsupported cpu type "pinned" for component "rt-worker"`,
			},
		}

		for _, tc := range invalidCPUCases {
			t.Run(tc.name, func(t *testing.T) {
				deployMgr, _, db := setupTestMargoEnvironment(t, "rm-invalid-cpu")
				deviceID := "rt-device-invalid-cpu"
				dev := buildResourceMatcherTestDevice(deviceID, 4.0, 4.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
					sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
					sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
				})
				registerTestDevice(t, ctx, db, dev)

				appPkg, req := buildSyntheticDeployment(t, "invalid-cpu-dep", deviceID, nil, []syntheticComponentSpec{
					{name: "rt-worker", constraints: makeDeviceConstraints([]margoNonStdAPI.DeploymentCpuRequirement{tc.cpuReq}, nil)},
				})

				resp, err := deployMgr.CreateDeployment(ctx, req, appPkg)
				require.Error(t, err)
				assert.Nil(t, resp)
				assert.True(t, errors.Is(err, resourcematcher.ErrInvalidCapacity), "expected ErrInvalidCapacity, got: %v", err)
				assert.Contains(t, err.Error(), tc.wantErrSubstring)
			})
		}
	})

	t.Run("rejects exclusive L3 request on shared-only cache device and L3 request on device without L3 cache", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-unsupported-device-cache")

		sharedOnlyDev := buildResourceMatcherTestDevice("dev-shared-cache-only", 4.0, 4.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		})
		registerTestDevice(t, ctx, db, sharedOnlyDev)

		noL3Dev := buildResourceMatcherTestDevice("dev-no-l3-cache", 4.0, 4.0, "", nil)
		registerTestDevice(t, ctx, db, noL3Dev)

		exclusiveL3Constraints := makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
			makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "4Mi"),
		})

		appPkg1, req1 := buildSyntheticDeployment(t, "excl-on-shared-only", sharedOnlyDev.Properties.Id, exclusiveL3Constraints, nil)
		resp1, err := deployMgr.CreateDeployment(ctx, req1, appPkg1)
		require.Error(t, err)
		assert.Nil(t, resp1)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity), "expected ErrInsufficientCapacity, got: %v", err)
		assert.Contains(t, err.Error(), `device does not support "exclusive" cache allocation on l3`)

		appPkg2, req2 := buildSyntheticDeployment(t, "excl-on-no-l3", noL3Dev.Properties.Id, exclusiveL3Constraints, nil)
		resp2, err := deployMgr.CreateDeployment(ctx, req2, appPkg2)
		require.Error(t, err)
		assert.Nil(t, resp2)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity), "expected ErrInsufficientCapacity, got: %v", err)
		assert.Contains(t, err.Error(), "device has no l3 cache capability")
	})
}

func TestCreateDeployment_ResourceMatcher_ProfileFallbackAndComponentOverride(t *testing.T) {
	ctx := context.Background()

	t.Run("falls back to profile-level CPU and L3 cache requirements when components omit them", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-profile-fallback")
		deviceID := "dev-profile-fallback"
		dev := buildResourceMatcherTestDevice(deviceID, 4.0, 2.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		})
		registerTestDevice(t, ctx, db, dev)

		// Profile requests 2 isolated cores and 10Mi exclusive L3; component declares no constraints.
		profileConstraints := makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(2.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "10Mi")},
		)
		appPkg1, req1 := buildSyntheticDeployment(t, "profile-fallback-1", deviceID, profileConstraints, []syntheticComponentSpec{
			{name: "comp-no-constraints", constraints: nil},
		})

		resp1, err := deployMgr.CreateDeployment(ctx, req1, appPkg1)
		require.NoError(t, err)
		require.NotNil(t, resp1)

		stored1, err := db.GetDeployment(ctx, *resp1.Id)
		require.NoError(t, err)
		assertDeploymentReservedCapacity(t, stored1, float32(2.0), int64(10*1024*1024))

		// Subsequent profile-level deployment exceeding remaining 2 cores must be rejected.
		tooManyCores := makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(3.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "4Mi")},
		)
		appPkgCPUFail, reqCPUFail := buildSyntheticDeployment(t, "profile-fallback-cpu-exceed", deviceID, tooManyCores, nil)
		_, err = deployMgr.CreateDeployment(ctx, reqCPUFail, appPkgCPUFail)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity))
		assert.Contains(t, err.Error(), "insufficient isolated cpu cores: needs 3.0, device has 4.0 total, 2.0 already allocated, 2.0 remaining")

		// Subsequent profile-level deployment exceeding remaining 6Mi exclusive L3 must be rejected.
		tooMuchCache := makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "8Mi")},
		)
		appPkgCacheFail, reqCacheFail := buildSyntheticDeployment(t, "profile-fallback-cache-exceed", deviceID, tooMuchCache, nil)
		_, err = deployMgr.CreateDeployment(ctx, reqCacheFail, appPkgCacheFail)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity))
		assert.Contains(t, err.Error(), "exclusive cache requested")

		// Subsequent profile-level deployment fitting exact remaining capacity (2 cores, 6Mi) must succeed.
		exactFit := makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(2.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "6Mi")},
		)
		appPkgFit, reqFit := buildSyntheticDeployment(t, "profile-fallback-fit", deviceID, exactFit, nil)
		respFit, err := deployMgr.CreateDeployment(ctx, reqFit, appPkgFit)
		require.NoError(t, err)
		require.NotNil(t, respFit)
	})

	t.Run("component-level CPU and L3 cache requirements override profile-level requirements and sum across components", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-component-override")
		deviceID := "dev-component-override"
		dev := buildResourceMatcherTestDevice(deviceID, 4.0, 2.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		})
		registerTestDevice(t, ctx, db, dev)

		// Profile declares oversized requirements (10 cores, 64Mi L3) that exceed device capacity.
		oversizedProfile := makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(10.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "64Mi")},
		)

		// Two components override with 1.5 (ceiled to 2.0) + 1.0 = 3.0 isolated cores and 6Mi + 4Mi = 10Mi exclusive L3.
		components := []syntheticComponentSpec{
			{
				name: "comp-a",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.5, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "6Mi")},
				),
			},
			{
				name: "comp-b",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "4Mi")},
				),
			},
		}

		appPkg, req := buildSyntheticDeployment(t, "component-override-1", deviceID, oversizedProfile, components)
		resp, err := deployMgr.CreateDeployment(ctx, req, appPkg)
		require.NoError(t, err, "component-level constraints must override oversized profile-level constraints")
		require.NotNil(t, resp)

		stored, err := db.GetDeployment(ctx, *resp.Id)
		require.NoError(t, err)
		assertDeploymentReservedCapacity(t, stored, float32(3.0), int64(10*1024*1024))

		// Remaining capacity is 1.0 isolated core and 6Mi exclusive L3.
		// Requesting 2.0 isolated cores fails; requesting 1.0 isolated core + 6Mi exclusive L3 succeeds.
		appPkgTooMuch, reqTooMuch := buildSyntheticDeployment(t, "component-override-too-much", deviceID, nil, []syntheticComponentSpec{
			{
				name: "comp-c",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(2.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "4Mi")},
				),
			},
		})
		_, err = deployMgr.CreateDeployment(ctx, reqTooMuch, appPkgTooMuch)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity))
		assert.Contains(t, err.Error(), "insufficient isolated cpu cores: needs 2.0, device has 4.0 total, 3.0 already allocated, 1.0 remaining")

		appPkgExact, reqExact := buildSyntheticDeployment(t, "component-override-exact", deviceID, nil, []syntheticComponentSpec{
			{
				name: "comp-d",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "6Mi")},
				),
			},
		})
		respExact, err := deployMgr.CreateDeployment(ctx, reqExact, appPkgExact)
		require.NoError(t, err)
		require.NotNil(t, respExact)
	})

	t.Run("mixed per-resource scoping falls back independently for whichever resource components omit", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-mixed-scoping")
		deviceID := "dev-mixed-scoping"
		dev := buildResourceMatcherTestDevice(deviceID, 4.0, 2.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		})
		registerTestDevice(t, ctx, db, dev)

		// Deploy 1: Profile declares 3 isolated cores + 10Mi exclusive L3; component overrides ONLY CPU (1 isolated core).
		// Expected effective reservation: 1.0 isolated core (component) + 10Mi exclusive L3 (profile fallback).
		profile1 := makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(3.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "10Mi")},
		)
		appPkg1, req1 := buildSyntheticDeployment(t, "mixed-cpu-override", deviceID, profile1, []syntheticComponentSpec{
			{
				name: "cpu-only-comp",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					nil,
				),
			},
		})
		resp1, err := deployMgr.CreateDeployment(ctx, req1, appPkg1)
		require.NoError(t, err)
		stored1, err := db.GetDeployment(ctx, *resp1.Id)
		require.NoError(t, err)
		assertDeploymentReservedCapacity(t, stored1, float32(1.0), int64(10*1024*1024))

		// Deploy 2: Profile declares 3 isolated cores + 12Mi exclusive L3; component overrides ONLY L3 cache (6Mi exclusive).
		// Expected effective reservation: 3.0 isolated cores (profile fallback) + 6Mi exclusive L3 (component).
		// Combined with Deploy 1: 1.0 + 3.0 = 4.0 isolated cores (fits!) and 10Mi + 6Mi = 16Mi exclusive L3 (fits!).
		profile2 := makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(3.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "12Mi")},
		)
		appPkg2, req2 := buildSyntheticDeployment(t, "mixed-cache-override", deviceID, profile2, []syntheticComponentSpec{
			{
				name: "cache-only-comp",
				constraints: makeDeviceConstraints(
					nil,
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "6Mi")},
				),
			},
		})
		resp2, err := deployMgr.CreateDeployment(ctx, req2, appPkg2)
		require.NoError(t, err)
		stored2, err := db.GetDeployment(ctx, *resp2.Id)
		require.NoError(t, err)
		assertDeploymentReservedCapacity(t, stored2, float32(3.0), int64(6*1024*1024))
	})
}

func TestCreateDeployment_ResourceMatcher_IndependentSequentialAccumulation(t *testing.T) {
	ctx := context.Background()

	t.Run("rejects deployment when exclusive L3 cache is exhausted even while isolated CPU cores remain available", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-accum-l3-exhausted")
		deviceID := "dev-l3-exhausted"
		dev := buildResourceMatcherTestDevice(deviceID, 8.0, 4.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		})
		registerTestDevice(t, ctx, db, dev)

		// Deployment 1: 1 isolated core + 10Mi exclusive L3 -> remaining: 7 cores, 6Mi L3.
		dep1Pkg, dep1Req := buildSyntheticDeployment(t, "accum-l3-1", deviceID, nil, []syntheticComponentSpec{
			{
				name: "rt-1",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "10Mi")},
				),
			},
		})
		resp1, err := deployMgr.CreateDeployment(ctx, dep1Req, dep1Pkg)
		require.NoError(t, err)
		require.NotNil(t, resp1)

		// Deployment 2: 1 isolated core + 6Mi exclusive L3 -> remaining: 6 cores, 0Mi L3.
		dep2Pkg, dep2Req := buildSyntheticDeployment(t, "accum-l3-2", deviceID, nil, []syntheticComponentSpec{
			{
				name: "rt-2",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "6Mi")},
				),
			},
		})
		resp2, err := deployMgr.CreateDeployment(ctx, dep2Req, dep2Pkg)
		require.NoError(t, err)
		require.NotNil(t, resp2)

		// Deployment 3: 1 isolated core (6 remain!) + 2Mi exclusive L3 (0 remain!) -> must fail on L3 cache.
		dep3Pkg, dep3Req := buildSyntheticDeployment(t, "accum-l3-3-rejected", deviceID, nil, []syntheticComponentSpec{
			{
				name: "rt-3",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "2Mi")},
				),
			},
		})
		resp3, err := deployMgr.CreateDeployment(ctx, dep3Req, dep3Pkg)
		require.Error(t, err)
		assert.Nil(t, resp3)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity), "expected ErrInsufficientCapacity, got: %v", err)
		assert.Contains(t, err.Error(), "exclusive cache requested 2097152 bytes exceeds available exclusive l3 cache 0 bytes (total 16777216, already allocated 16777216)")

		// Deployment 4: 2 isolated cores with no L3 cache request -> succeeds because CPU cores remain available.
		dep4Pkg, dep4Req := buildSyntheticDeployment(t, "accum-l3-4-cpu-only", deviceID, nil, []syntheticComponentSpec{
			{
				name: "rt-4",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(2.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					nil,
				),
			},
		})
		resp4, err := deployMgr.CreateDeployment(ctx, dep4Req, dep4Pkg)
		require.NoError(t, err, "CPU-only deployment must still succeed when only exclusive L3 cache is exhausted")
		require.NotNil(t, resp4)

		activeDeps, err := db.GetActiveDeploymentsByDevice(ctx, deviceID)
		require.NoError(t, err)
		assert.Len(t, activeDeps, 3, "only the 3 accepted deployments should be active")
	})

	t.Run("rejects deployment when isolated CPU cores are exhausted even while exclusive L3 cache remains available", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-accum-cpu-exhausted")
		deviceID := "dev-cpu-exhausted"
		dev := buildResourceMatcherTestDevice(deviceID, 4.0, 4.0, "32Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		})
		registerTestDevice(t, ctx, db, dev)

		// Deployment 1: 2 isolated cores + 4Mi exclusive L3 -> remaining: 2 cores, 28Mi L3.
		dep1Pkg, dep1Req := buildSyntheticDeployment(t, "accum-cpu-1", deviceID, nil, []syntheticComponentSpec{
			{
				name: "rt-1",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(2.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "4Mi")},
				),
			},
		})
		_, err := deployMgr.CreateDeployment(ctx, dep1Req, dep1Pkg)
		require.NoError(t, err)

		// Deployment 2: 2 isolated cores + 4Mi exclusive L3 -> remaining: 0 cores, 24Mi L3.
		dep2Pkg, dep2Req := buildSyntheticDeployment(t, "accum-cpu-2", deviceID, nil, []syntheticComponentSpec{
			{
				name: "rt-2",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(2.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "4Mi")},
				),
			},
		})
		_, err = deployMgr.CreateDeployment(ctx, dep2Req, dep2Pkg)
		require.NoError(t, err)

		// Deployment 3: 1 isolated core (0 remain!) + 4Mi exclusive L3 (24Mi remain!) -> must fail on isolated CPU.
		dep3Pkg, dep3Req := buildSyntheticDeployment(t, "accum-cpu-3-rejected", deviceID, nil, []syntheticComponentSpec{
			{
				name: "rt-3",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "4Mi")},
				),
			},
		})
		resp3, err := deployMgr.CreateDeployment(ctx, dep3Req, dep3Pkg)
		require.Error(t, err)
		assert.Nil(t, resp3)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity), "expected ErrInsufficientCapacity, got: %v", err)
		assert.Contains(t, err.Error(), "insufficient isolated cpu cores: needs 1.0, device has 4.0 total, 4.0 already allocated, 0.0 remaining")

		// Deployment 4: shared CPU + 8Mi exclusive L3 -> succeeds because exclusive L3 cache and shared CPU remain available.
		dep4Pkg, dep4Req := buildSyntheticDeployment(t, "accum-cpu-4-l3-and-shared-cpu", deviceID, nil, []syntheticComponentSpec{
			{
				name: "rt-4",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(2.0, margoNonStdAPI.DeploymentCpuRequirementTypeShared)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "8Mi")},
				),
			},
		})
		resp4, err := deployMgr.CreateDeployment(ctx, dep4Req, dep4Pkg)
		require.NoError(t, err, "shared CPU + exclusive L3 deployment must still succeed when only isolated CPU cores are exhausted")
		require.NotNil(t, resp4)

		activeDeps, err := db.GetActiveDeploymentsByDevice(ctx, deviceID)
		require.NoError(t, err)
		assert.Len(t, activeDeps, 3, "only the 3 accepted deployments should be active")
	})

	t.Run("accumulated exclusive L3 reservations reduce available shared L3 cache headroom", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-accum-shared-vs-exclusive-l3")
		deviceID := "dev-shared-excl-l3"
		dev := buildResourceMatcherTestDevice(deviceID, 8.0, 4.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		})
		registerTestDevice(t, ctx, db, dev)

		// Reserve 12Mi exclusive L3 -> only 4Mi remains available for shared L3.
		dep1Pkg, dep1Req := buildSyntheticDeployment(t, "excl-12mi", deviceID, makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
			makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "12Mi"),
		}), nil)
		_, err := deployMgr.CreateDeployment(ctx, dep1Req, dep1Pkg)
		require.NoError(t, err)

		// Shared L3 requesting 8Mi exceeds remaining 4Mi headroom -> rejected.
		dep2Pkg, dep2Req := buildSyntheticDeployment(t, "shared-8mi-fail", deviceID, makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
			makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationShared, "8Mi"),
		}), nil)
		_, err = deployMgr.CreateDeployment(ctx, dep2Req, dep2Pkg)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity))
		assert.Contains(t, err.Error(), "shared cache requested")

		// Shared L3 requesting 4Mi fits within remaining 4Mi headroom -> accepted.
		dep3Pkg, dep3Req := buildSyntheticDeployment(t, "shared-4mi-ok", deviceID, makeDeviceConstraints(nil, []margoNonStdAPI.DeploymentCacheRequirement{
			makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationShared, "4Mi"),
		}), nil)
		resp3, err := deployMgr.CreateDeployment(ctx, dep3Req, dep3Pkg)
		require.NoError(t, err)
		require.NotNil(t, resp3)
	})
}

func TestDeleteDeployment_ResourceMatcher_ReleasesCPUAndL3CacheReservations(t *testing.T) {
	ctx := context.Background()

	t.Run("DeleteDeployment retains reservations while REMOVING and releases both isolated CPU and exclusive L3 cache once REMOVED", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-delete-releases-both")
		deviceID := "dev-delete-both"
		dev := buildResourceMatcherTestDevice(deviceID, 4.0, 2.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		})
		registerTestDevice(t, ctx, db, dev)

		// Deploy A: 3 isolated cores + 10Mi exclusive L3.
		depAPkg, depAReq := buildSyntheticDeployment(t, "deploy-a", deviceID, nil, []syntheticComponentSpec{
			{
				name: "worker-a",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(3.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "10Mi")},
				),
			},
		})
		respA, err := deployMgr.CreateDeployment(ctx, depAReq, depAPkg)
		require.NoError(t, err)
		require.NotNil(t, respA)
		require.NotNil(t, respA.Id)

		// Deploy B: 1 isolated core + 6Mi exclusive L3 -> device is now 100% saturated on both CPU (4/4) and L3 (16/16Mi).
		depBPkg, depBReq := buildSyntheticDeployment(t, "deploy-b", deviceID, nil, []syntheticComponentSpec{
			{
				name: "worker-b",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "6Mi")},
				),
			},
		})
		respB, err := deployMgr.CreateDeployment(ctx, depBReq, depBPkg)
		require.NoError(t, err)
		require.NotNil(t, respB)

		// Initiate deletion of Deploy A -> transitions to REMOVING.
		deletedA, err := deployMgr.DeleteDeployment(ctx, *respA.Id)
		require.NoError(t, err)
		require.NotNil(t, deletedA.Status)
		require.NotNil(t, deletedA.Status.State)
		assert.Equal(t, margoNonStdAPI.ApplicationDeploymentStatusState(DeploymentStateRemoving), *deletedA.Status.State)

		// While Deploy A is still REMOVING, neither isolated CPU nor exclusive L3 cache is released yet.
		cpuOnlyPkg, cpuOnlyReq := buildSyntheticDeployment(t, "probe-cpu-while-removing", deviceID, makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			nil,
		), nil)
		_, err = deployMgr.CreateDeployment(ctx, cpuOnlyReq, cpuOnlyPkg)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity), "isolated CPU must remain reserved while REMOVING")

		l3OnlyPkg, l3OnlyReq := buildSyntheticDeployment(t, "probe-l3-while-removing", deviceID, makeDeviceConstraints(
			nil,
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "2Mi")},
		), nil)
		_, err = deployMgr.CreateDeployment(ctx, l3OnlyReq, l3OnlyPkg)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity), "exclusive L3 cache must remain reserved while REMOVING")

		// Confirm removal completion -> transitions Deploy A to REMOVED and releases its 3 cores and 10Mi L3.
		require.NoError(t, deployMgr.ProcessDeploymentEvent(ctx, *respA.Id, EventRemovalSuccess, "device confirmed removal", nil))

		removedA, err := deployMgr.GetDeployments(ctx, *respA.Id)
		require.NoError(t, err)
		require.NotNil(t, removedA.Status)
		require.NotNil(t, removedA.Status.State)
		assert.Equal(t, margoNonStdAPI.ApplicationDeploymentStatusState(DeploymentStateRemoved), *removedA.Status.State)

		activeDeps, err := db.GetActiveDeploymentsByDevice(ctx, deviceID)
		require.NoError(t, err)
		require.Len(t, activeDeps, 1)
		assert.Equal(t, *respB.Id, *activeDeps[0].DeploymentRequest.Id)

		// Deploy B still holds 1 core and 6Mi L3, so requesting 4 cores or 12Mi L3 must still fail.
		overCPUPkg, overCPUReq := buildSyntheticDeployment(t, "deploy-over-cpu", deviceID, makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(4.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "8Mi")},
		), nil)
		_, err = deployMgr.CreateDeployment(ctx, overCPUReq, overCPUPkg)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity))
		assert.Contains(t, err.Error(), "insufficient isolated cpu cores: needs 4.0, device has 4.0 total, 1.0 already allocated, 3.0 remaining")

		overL3Pkg, overL3Req := buildSyntheticDeployment(t, "deploy-over-l3", deviceID, makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(2.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "12Mi")},
		), nil)
		_, err = deployMgr.CreateDeployment(ctx, overL3Req, overL3Pkg)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity))
		assert.Contains(t, err.Error(), "exclusive cache requested")

		// Deploy C matching the exact capacity freed by Deploy A (3 isolated cores + 10Mi exclusive L3) must succeed.
		depCPkg, depCReq := buildSyntheticDeployment(t, "deploy-c-replaces-a", deviceID, nil, []syntheticComponentSpec{
			{
				name: "worker-c",
				constraints: makeDeviceConstraints(
					[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(3.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
					[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "10Mi")},
				),
			},
		})
		respC, err := deployMgr.CreateDeployment(ctx, depCReq, depCPkg)
		require.NoError(t, err, "deployment within released isolated CPU and exclusive L3 capacity must succeed")
		require.NotNil(t, respC)

		activeDepsAfter, err := db.GetActiveDeploymentsByDevice(ctx, deviceID)
		require.NoError(t, err)
		assert.Len(t, activeDepsAfter, 2)
	})

	t.Run("DeleteDeployment + removal completion unblocks exclusive L3 cache exhaustion while CPU was already available", func(t *testing.T) {
		deployMgr, _, db := setupTestMargoEnvironment(t, "rm-delete-releases-l3")
		deviceID := "dev-delete-l3"
		dev := buildResourceMatcherTestDevice(deviceID, 8.0, 4.0, "16Mi", []sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
		})
		registerTestDevice(t, ctx, db, dev)

		// Deploy 1 consumes all 16Mi exclusive L3 while only using 1 of 8 isolated cores.
		dep1Pkg, dep1Req := buildSyntheticDeployment(t, "l3-full-1", deviceID, makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "16Mi")},
		), nil)
		resp1, err := deployMgr.CreateDeployment(ctx, dep1Req, dep1Pkg)
		require.NoError(t, err)

		// Deploy 2 needs 1 core + 8Mi exclusive L3 -> blocked solely by L3 exhaustion.
		dep2Pkg, dep2Req := buildSyntheticDeployment(t, "l3-next-2", deviceID, makeDeviceConstraints(
			[]margoNonStdAPI.DeploymentCpuRequirement{makeCPUReq(1.0, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated)},
			[]margoNonStdAPI.DeploymentCacheRequirement{makeCacheReq(margoNonStdAPI.L3, margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive, "8Mi")},
		), nil)
		_, err = deployMgr.CreateDeployment(ctx, dep2Req, dep2Pkg)
		require.Error(t, err)
		assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity))
		assert.Contains(t, err.Error(), "exclusive cache requested")

		// Delete + confirm removal releases exclusive L3 cache so Deploy 2 succeeds.
		_, err = deployMgr.DeleteDeployment(ctx, *resp1.Id)
		require.NoError(t, err)
		require.NoError(t, deployMgr.ProcessDeploymentEvent(ctx, *resp1.Id, EventRemovalSuccess, "removal confirmed", nil))

		resp2, err := deployMgr.CreateDeployment(ctx, dep2Req, dep2Pkg)
		require.NoError(t, err, "deployment requiring exclusive L3 cache must succeed after previous deployment is REMOVED")
		require.NotNil(t, resp2)
	})
}
