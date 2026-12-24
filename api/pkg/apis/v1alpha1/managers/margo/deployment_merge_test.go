package margo

import (
	"context"
	"testing"

	"github.com/eclipse-symphony/symphony/api/internal/margotest"
	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	p "github.com/margo/sandbox/shared-lib/pointers"
	"github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeploymentMerge_HelmAndCompose(t *testing.T) {
	appPkg := setupTestAppPackage(t)
	deployMgr := setupTestDeploymentManager(t)
	ctx := context.Background()

	testCases := []struct {
		name              string
		deploymentName    string
		deviceID          string
		profileType       margoNonStdAPI.DeploymentExecutionProfileType
		componentNames    []string
		catIndex          int
		catName           string
		wantCatRepo       string
		cyclicIndex       int
		cyclicName        string
		wantCyclicPeriod  int
		wantProfileMemory string
		wantProfileStore  string
	}{
		{
			name:              "2.4.A Helm Device Deployment",
			deploymentName:    "rt-helm-deployment-01",
			deviceID:          "helm-device-01",
			profileType:       margoNonStdAPI.DeploymentExecutionProfileType("helm"),
			componentNames:    []string{"caterpillar", "cyclictest", "stressng"},
			catIndex:          0,
			catName:           "caterpillar",
			wantCatRepo:       "oci://harbor.machine:8443/library/caterpillar",
			cyclicIndex:       1,
			cyclicName:        "cyclictest",
			wantCyclicPeriod:  16,
			wantProfileMemory: "1024Mi",
			wantProfileStore:  "2Gi",
		},
		{
			name:              "2.4.B Compose Device Deployment",
			deploymentName:    "rt-compose-deployment-01",
			deviceID:          "compose-device-01",
			profileType:       margoNonStdAPI.DeploymentExecutionProfileType("compose"),
			componentNames:    []string{"cyclictest_compose", "stressng_compose", "caterpillar_compose"},
			catIndex:          2,
			catName:           "caterpillar_compose",
			wantCatRepo:       "oci://harbor.machine:8443/library/caterpillar-compose-archive",
			cyclicIndex:       0,
			cyclicName:        "cyclictest_compose",
			wantCyclicPeriod:  25,
			wantProfileMemory: "1024Mi",
			wantProfileStore:  "1Gi",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := buildSkeletonDeploymentRequest(
				tc.deploymentName,
				"rt-benchmark-experiment-suite",
				tc.deviceID,
				tc.profileType,
				tc.componentNames,
			)
			require.NoError(t, err)

			resp, err := deployMgr.CreateDeployment(ctx, req, appPkg)
			require.NoError(t, err, "CreateDeployment for %s profile must succeed", tc.profileType)
			require.NotNil(t, resp)
			t.Cleanup(func() {
				if resp != nil && resp.Id != nil {
					_, _ = deployMgr.DeleteDeployment(ctx, *resp.Id)
					_ = deployMgr.ProcessDeploymentEvent(ctx, *resp.Id, EventRemovalSuccess, "test cleanup confirmed removal", nil)
				}
			})

			// Assert profile-level memory & storage constraints survived
			require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints)
			require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory)
			assert.Equal(t, tc.wantProfileMemory, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory.Size)
			require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Storage)
			assert.Equal(t, tc.wantProfileStore, *resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Storage)

			// Assert caterpillar component has CPU isolated, L3 cache exclusive, and eligibilityRules
			mergedCat, err := resp.Spec.DeploymentProfile.Components[tc.catIndex].AsDeploymentProfileComponent()
			require.NoError(t, err)
			assert.Equal(t, tc.catName, mergedCat.Name)
			assert.Equal(t, tc.wantCatRepo, mergedCat.Properties.Repository)
			require.NotNil(t, mergedCat.DeviceConstraints)
			require.NotNil(t, mergedCat.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, mergedCat.DeviceConstraints.CapacityRequirements.Cpu)
			require.Len(t, *mergedCat.DeviceConstraints.CapacityRequirements.Cpu, 1)
			catCPU := (*mergedCat.DeviceConstraints.CapacityRequirements.Cpu)[0]
			assert.Equal(t, float32(1), catCPU.Cores)
			require.NotNil(t, catCPU.Type)
			assert.Equal(t, margoNonStdAPI.DeploymentCpuRequirementType("isolated"), *catCPU.Type)

			require.NotNil(t, mergedCat.DeviceConstraints.CapacityRequirements.Cache)
			require.Len(t, *mergedCat.DeviceConstraints.CapacityRequirements.Cache, 1)
			catCache := (*mergedCat.DeviceConstraints.CapacityRequirements.Cache)[0]
			assert.Equal(t, margoNonStdAPI.DeploymentCacheRequirementLevel("L3"), catCache.Level)
			assert.Equal(t, margoNonStdAPI.DeploymentCacheRequirementAllocation("exclusive"), catCache.Allocation)
			assert.Equal(t, "9216Ki", catCache.Size)
			require.NotNil(t, mergedCat.DeviceConstraints.EligibilityRules)
			require.Len(t, *mergedCat.DeviceConstraints.EligibilityRules, 1)

			// Assert cyclictest component has RT workload scheduling attributes
			mergedCyclic, err := resp.Spec.DeploymentProfile.Components[tc.cyclicIndex].AsDeploymentProfileComponent()
			require.NoError(t, err)
			assert.Equal(t, tc.cyclicName, mergedCyclic.Name)
			require.NotNil(t, mergedCyclic.Workload)
			require.NotNil(t, mergedCyclic.Workload.Scheduling)
			assert.Equal(t, margoNonStdAPI.RealTime, *mergedCyclic.Workload.Scheduling)
			require.NotNil(t, mergedCyclic.Workload.Priority)
			assert.Equal(t, 95, *mergedCyclic.Workload.Priority)
			require.NotNil(t, mergedCyclic.Workload.Nice)
			assert.Equal(t, 10, *mergedCyclic.Workload.Nice)
			require.NotNil(t, mergedCyclic.Workload.Deadline)
			require.NotNil(t, mergedCyclic.Workload.Deadline.Deadline)
			assert.Equal(t, 10, *mergedCyclic.Workload.Deadline.Deadline)
			require.NotNil(t, mergedCyclic.Workload.Deadline.Period)
			assert.Equal(t, tc.wantCyclicPeriod, *mergedCyclic.Workload.Deadline.Period)
			require.NotNil(t, mergedCyclic.Workload.Deadline.Runtime)
			assert.Equal(t, 5, *mergedCyclic.Workload.Deadline.Runtime)
		})
	}

	t.Run("2.4.C Parameter Override Validation And Package Profile Constraints Preservation", func(t *testing.T) {
		freshAppPkg := setupTestAppPackage(t)
		req, err := buildSkeletonDeploymentRequest(
			"rt-helm-override-deployment",
			"rt-benchmark-experiment-suite",
			"helm-device-01",
			margoNonStdAPI.DeploymentExecutionProfileType("helm"),
			[]string{"caterpillar", "cyclictest", "stressng"},
		)
		require.NoError(t, err)

		params := margoNonStdAPI.DeploymentParameters{
			"cyclictestThreads": margoNonStdAPI.DeploymentParameterValue{
				Value: 2,
				Targets: []margoNonStdAPI.DeploymentParameterTarget{
					{
						Pointer:    "cyclictest.threads",
						Components: []string{"cyclictest"},
					},
				},
			},
		}
		req.Spec.Parameters = &params

		resp, err := deployMgr.CreateDeployment(ctx, req, freshAppPkg)
		require.NoError(t, err)
		require.NotNil(t, resp)
		t.Cleanup(func() {
			if resp != nil && resp.Id != nil {
				_, _ = deployMgr.DeleteDeployment(ctx, *resp.Id)
				_ = deployMgr.ProcessDeploymentEvent(ctx, *resp.Id, EventRemovalSuccess, "test cleanup confirmed removal", nil)
			}
		})

		require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints)
		require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements)
		require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory)
		assert.Equal(t, "1024Mi", resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory.Size)
		require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Storage)
		assert.Equal(t, "2Gi", *resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Storage)

		// Verify valid parameter override is preserved in deployment response
		require.NotNil(t, resp.Spec.Parameters, "merged parameters must be present in deployment response")
		overriddenParam, exists := (*resp.Spec.Parameters)["cyclictestThreads"]
		require.True(t, exists, "overridden cyclictestThreads parameter must be present")
		assert.EqualValues(t, 2, overriddenParam.Value, "cyclictestThreads parameter value must equal overridden scalar value 2")
		require.Len(t, overriddenParam.Targets, 1)
		assert.Equal(t, "cyclictest.threads", overriddenParam.Targets[0].Pointer)

		// Verify unknown parameter override is rejected
		badReq, err := buildSkeletonDeploymentRequest(
			"rt-helm-bad-param",
			"rt-benchmark-experiment-suite",
			"helm-device-01",
			margoNonStdAPI.DeploymentExecutionProfileType("helm"),
			[]string{"caterpillar", "cyclictest", "stressng"},
		)
		require.NoError(t, err)
		badParams := margoNonStdAPI.DeploymentParameters{
			"nonExistentParameter": margoNonStdAPI.DeploymentParameterValue{
				Value: "invalid",
			},
		}
		badReq.Spec.Parameters = &badParams

		_, err = deployMgr.CreateDeployment(ctx, badReq, freshAppPkg)
		require.Error(t, err, "unknown parameter override must fail MergeWithAppPackage")
		assert.Contains(t, err.Error(), "nonExistentParameter")
		assert.Contains(t, err.Error(), "doesn't exist in the application description")
	})
}

// buildFullSpecRTDevice constructs a realistic RT-capable device supporting all CPU classes
// (performance, efficiency, low-power), isolated and shared cores, L3 exclusive/shared cache,
// memory bandwidth allocation types, all four workload scheduling classes, and supplier labels.
func buildFullSpecRTDevice(
	id string,
	deploymentType sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes,
) *sbi.DeviceCapabilitiesManifest {
	dev := buildRTTestDevice(id, "Industrial Edge", "RT-FullSpec-Node", "SN-RT-FULL-01")
	withRTTestCPU(
		dev,
		sbi.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
		sbi.DeviceCapabilitiesManifestPropertiesCpusClassPerformance,
		sbi.DeviceCapabilitiesManifestPropertiesCpusTypeIsolated,
		8.0,
		3200.0,
		5000.0,
	)
	withRTTestCPU(
		dev,
		sbi.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
		sbi.DeviceCapabilitiesManifestPropertiesCpusClassEfficiency,
		sbi.DeviceCapabilitiesManifestPropertiesCpusTypeShared,
		4.0,
		2200.0,
		3600.0,
	)
	withRTTestCPU(
		dev,
		sbi.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
		sbi.DeviceCapabilitiesManifestPropertiesCpusClassLowPower,
		sbi.DeviceCapabilitiesManifestPropertiesCpusTypeShared,
		2.0,
		1200.0,
		2000.0,
	)
	withRTTestCache(
		dev,
		sbi.DeviceCapabilitiesManifestPropertiesCacheLevelL3,
		[]sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		},
		"16384Ki",
	)
	withRTTestMemory(
		dev,
		"8192Mi",
		[]sbi.DeviceCapabilitiesManifestPropertiesMemoryBandwidthAllocationTypes{
			sbi.PercentThrottling,
			sbi.RateLimiting,
		},
	)
	dev.Properties.Storage = p.Ptr("64Gi")
	dev.Properties.SupportedDeploymentTypes = &[]sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes{
		deploymentType,
	}
	dev.Properties.SupportedRuntimes = &[]sbi.DeviceCapabilitiesManifestPropertiesSupportedRuntimes{
		sbi.DeviceCapabilitiesManifestPropertiesSupportedRuntimesOci,
	}
	dev.Properties.Workload = &struct {
		SchedulingTypes *[]sbi.WorkloadSchedulingType `json:"schedulingTypes,omitempty"`
	}{
		SchedulingTypes: &[]sbi.WorkloadSchedulingType{
			sbi.RealTime,
			sbi.Deadline,
			sbi.BestEffort,
			sbi.Background,
		},
	}
	withRTTestLabels(dev, map[string]interface{}{
		"rt-tier": "critical",
		"zone":    "edge-cell-a",
	})
	return dev
}

func requireMergedComponentByName(
	t *testing.T,
	components []margoNonStdAPI.DeploymentExecutionProfile_Components_Item,
	name string,
) margoNonStdAPI.DeploymentProfileComponent {
	t.Helper()
	for _, raw := range components {
		comp, err := raw.AsDeploymentProfileComponent()
		require.NoError(t, err)
		if comp.Name == name {
			return comp
		}
	}
	t.Fatalf("merged component %q not found", name)
	return margoNonStdAPI.DeploymentProfileComponent{}
}

func TestCreateDeployment_MergeFullRTSpec_HelmAndCompose(t *testing.T) {
	ctx := context.Background()

	profileCases := []struct {
		name               string
		deviceID           string
		deploymentType     sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes
		profileType        margoNonStdAPI.DeploymentExecutionProfileType
		wantProfileBW      margoNonStdAPI.MemoryBandwidthAllocation
		wantProfileStore   string
		wantDeployTypeRule string
		rtCompName         string
		dlCompName         string
		beCompName         string
		bgCompName         string
		wantRTRepo         string
		paramPointer       string
	}{
		{
			name:               "Helm",
			deviceID:           "helm-fullspec-merge-01",
			deploymentType:     sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm,
			profileType:        margoNonStdAPI.DeploymentExecutionProfileType("helm"),
			wantProfileBW:      margoNonStdAPI.MemoryBandwidthAllocation{Unit: margoNonStdAPI.Percent, Value: 40},
			wantProfileStore:   "4Gi",
			wantDeployTypeRule: "helm",
			rtCompName:         "rt-controller",
			dlCompName:         "dl-scheduler",
			beCompName:         "be-telemetry",
			bgCompName:         "bg-archiver",
			wantRTRepo:         "oci://harbor.machine:8443/library/rt-controller",
			paramPointer:       "controller/cycleUs",
		},
		{
			name:               "Compose",
			deviceID:           "compose-fullspec-merge-01",
			deploymentType:     sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesCompose,
			profileType:        margoNonStdAPI.DeploymentExecutionProfileType("compose"),
			wantProfileBW:      margoNonStdAPI.MemoryBandwidthAllocation{Unit: margoNonStdAPI.MBps, Value: 4800},
			wantProfileStore:   "2Gi",
			wantDeployTypeRule: "compose",
			rtCompName:         "rt_controller_compose",
			dlCompName:         "dl_scheduler_compose",
			beCompName:         "be_telemetry_compose",
			bgCompName:         "bg_archiver_compose",
			wantRTRepo:         "oci://harbor.machine:8443/library/rt-controller-compose",
			paramPointer:       "CONTROLLER_CYCLE_US",
		},
	}

	for _, pc := range profileCases {
		t.Run(pc.name, func(t *testing.T) {
			deployMgr, _, db := setupTestMargoEnvironment(t, PublishGroupName("merge-fullspec-"+pc.name))
			dev := buildFullSpecRTDevice(pc.deviceID, pc.deploymentType)
			require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
				TargetId:         pc.deviceID,
				TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/" + pc.deviceID,
				OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
				Capabilities:     dev,
			}))

			t.Run("FallbackMergePreservesAllRTFields", func(t *testing.T) {
				appPkg := parseTestAppPackageFromFile(t, margotest.ManagersTestdataPath(t, "rt-full-spec-margo.yaml"))
				req, err := buildSkeletonDeploymentRequest(
					"rt-fullspec-fallback-"+string(pc.profileType),
					"rt-full-spec-suite",
					pc.deviceID,
					pc.profileType,
					[]string{pc.rtCompName, pc.dlCompName, pc.beCompName, pc.bgCompName},
				)
				require.NoError(t, err)

				resp, err := deployMgr.CreateDeployment(ctx, req, appPkg)
				require.NoError(t, err)
				require.NotNil(t, resp)
				t.Cleanup(func() {
					if resp != nil && resp.Id != nil {
						_, _ = deployMgr.DeleteDeployment(ctx, *resp.Id)
						_ = deployMgr.ProcessDeploymentEvent(ctx, *resp.Id, EventRemovalSuccess, "cleanup", nil)
					}
				})

				// Profile-level memory bandwidthAllocation, storage, and eligibilityRules
				profDC := resp.Spec.DeploymentProfile.DeviceConstraints
				require.NotNil(t, profDC)
				require.NotNil(t, profDC.CapacityRequirements)
				require.NotNil(t, profDC.CapacityRequirements.Memory)
				assert.Equal(t, "2048Mi", profDC.CapacityRequirements.Memory.Size)
				require.NotNil(t, profDC.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(t, pc.wantProfileBW, *profDC.CapacityRequirements.Memory.BandwidthAllocation)
				require.NotNil(t, profDC.CapacityRequirements.Storage)
				assert.Equal(t, pc.wantProfileStore, *profDC.CapacityRequirements.Storage)
				require.NotNil(t, profDC.EligibilityRules)
				require.Len(t, *profDC.EligibilityRules, 1)
				require.NotNil(t, (*profDC.EligibilityRules)[0].PropertySelector)
				require.NotEmpty(t, (*profDC.EligibilityRules)[0].PropertySelector.MatchExpressions)
				require.NotNil(t, (*profDC.EligibilityRules)[0].PropertySelector.MatchExpressions[0].Values)
				assert.Equal(t, []interface{}{pc.wantDeployTypeRule}, *(*profDC.EligibilityRules)[0].PropertySelector.MatchExpressions[0].Values)

				// 1. real-time component: priority, performance/isolated CPU, L3 exclusive cache, percent BW, property & label rules
				rtComp := requireMergedComponentByName(t, resp.Spec.DeploymentProfile.Components, pc.rtCompName)
				assert.Equal(t, pc.wantRTRepo, rtComp.Properties.Repository)
				require.NotNil(t, rtComp.Workload)
				require.NotNil(t, rtComp.Workload.Scheduling)
				assert.Equal(t, margoNonStdAPI.RealTime, *rtComp.Workload.Scheduling)
				require.NotNil(t, rtComp.Workload.Priority)
				assert.Equal(t, 90, *rtComp.Workload.Priority)
				assert.Nil(t, rtComp.Workload.Nice)
				assert.Nil(t, rtComp.Workload.Deadline)

				require.NotNil(t, rtComp.DeviceConstraints)
				require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements)
				require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Cpu)
				require.Len(t, *rtComp.DeviceConstraints.CapacityRequirements.Cpu, 1)
				rtCPU := (*rtComp.DeviceConstraints.CapacityRequirements.Cpu)[0]
				assert.Equal(t, float32(1), rtCPU.Cores)
				require.NotNil(t, rtCPU.Class)
				assert.Equal(t, margoNonStdAPI.Performance, *rtCPU.Class)
				require.NotNil(t, rtCPU.Type)
				assert.Equal(t, margoNonStdAPI.DeploymentCpuRequirementTypeIsolated, *rtCPU.Type)
				require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Memory)
				require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(t, margoNonStdAPI.MemoryBandwidthAllocation{
					Unit:  margoNonStdAPI.Percent,
					Value: 35,
				}, *rtComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				require.NotNil(t, rtComp.DeviceConstraints.EligibilityRules)
				require.Len(t, *rtComp.DeviceConstraints.EligibilityRules, 1)
				require.NotNil(t, (*rtComp.DeviceConstraints.EligibilityRules)[0].PropertySelector)
				require.NotNil(t, (*rtComp.DeviceConstraints.EligibilityRules)[0].LabelSelector)
				require.NotEmpty(t, (*rtComp.DeviceConstraints.EligibilityRules)[0].LabelSelector.MatchExpressions)
				assert.Equal(t, "rt-tier", (*rtComp.DeviceConstraints.EligibilityRules)[0].LabelSelector.MatchExpressions[0].Key)

				// 2. deadline component: deadline/period/runtime, L3 shared cache, MBps BW, eligibilityRules
				dlComp := requireMergedComponentByName(t, resp.Spec.DeploymentProfile.Components, pc.dlCompName)
				require.NotNil(t, dlComp.Workload)
				require.NotNil(t, dlComp.Workload.Scheduling)
				assert.Equal(t, margoNonStdAPI.Deadline, *dlComp.Workload.Scheduling)
				require.NotNil(t, dlComp.Workload.Deadline)
				require.NotNil(t, dlComp.Workload.Deadline.Deadline)
				assert.Equal(t, 20, *dlComp.Workload.Deadline.Deadline)
				require.NotNil(t, dlComp.Workload.Deadline.Period)
				assert.Equal(t, 50, *dlComp.Workload.Deadline.Period)
				require.NotNil(t, dlComp.Workload.Deadline.Runtime)
				assert.Equal(t, 8, *dlComp.Workload.Deadline.Runtime)
				require.NotNil(t, dlComp.DeviceConstraints)
				require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements)
				require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements.Cache)
				require.Len(t, *dlComp.DeviceConstraints.CapacityRequirements.Cache, 1)
				assert.Equal(t, margoNonStdAPI.DeploymentCacheRequirement{
					Level:      margoNonStdAPI.L3,
					Allocation: margoNonStdAPI.DeploymentCacheRequirementAllocationShared,
					Size:       "2048Ki",
				}, (*dlComp.DeviceConstraints.CapacityRequirements.Cache)[0])
				require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements.Memory)
				require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(t, margoNonStdAPI.MemoryBandwidthAllocation{
					Unit:  margoNonStdAPI.MBps,
					Value: 2400,
				}, *dlComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				require.NotNil(t, dlComp.DeviceConstraints.EligibilityRules)
				require.Len(t, *dlComp.DeviceConstraints.EligibilityRules, 1)

				// 3. best-effort component: nice, efficiency/shared CPU, percent BW, property & label eligibilityRules
				beComp := requireMergedComponentByName(t, resp.Spec.DeploymentProfile.Components, pc.beCompName)
				require.NotNil(t, beComp.Workload)
				require.NotNil(t, beComp.Workload.Scheduling)
				assert.Equal(t, margoNonStdAPI.BestEffort, *beComp.Workload.Scheduling)
				require.NotNil(t, beComp.Workload.Nice)
				assert.Equal(t, 5, *beComp.Workload.Nice)
				require.NotNil(t, beComp.DeviceConstraints)
				require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements)
				require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements.Cpu)
				require.Len(t, *beComp.DeviceConstraints.CapacityRequirements.Cpu, 1)
				beCPU := (*beComp.DeviceConstraints.CapacityRequirements.Cpu)[0]
				assert.Equal(t, float32(1.5), beCPU.Cores)
				require.NotNil(t, beCPU.Class)
				assert.Equal(t, margoNonStdAPI.Efficiency, *beCPU.Class)
				require.NotNil(t, beCPU.Type)
				assert.Equal(t, margoNonStdAPI.DeploymentCpuRequirementTypeShared, *beCPU.Type)
				require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements.Memory)
				require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(t, margoNonStdAPI.MemoryBandwidthAllocation{
					Unit:  margoNonStdAPI.Percent,
					Value: 15,
				}, *beComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				require.NotNil(t, beComp.DeviceConstraints.EligibilityRules)
				require.Len(t, *beComp.DeviceConstraints.EligibilityRules, 1)
				require.NotNil(t, (*beComp.DeviceConstraints.EligibilityRules)[0].LabelSelector)
				require.NotEmpty(t, (*beComp.DeviceConstraints.EligibilityRules)[0].LabelSelector.MatchExpressions)
				assert.Equal(t, "zone", (*beComp.DeviceConstraints.EligibilityRules)[0].LabelSelector.MatchExpressions[0].Key)

				// 4. background component: nice, low-power/shared CPU, MBps BW, eligibilityRules
				bgComp := requireMergedComponentByName(t, resp.Spec.DeploymentProfile.Components, pc.bgCompName)
				require.NotNil(t, bgComp.Workload)
				require.NotNil(t, bgComp.Workload.Scheduling)
				assert.Equal(t, margoNonStdAPI.Background, *bgComp.Workload.Scheduling)
				require.NotNil(t, bgComp.Workload.Nice)
				assert.Equal(t, 19, *bgComp.Workload.Nice)
				require.NotNil(t, bgComp.DeviceConstraints)
				require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements)
				require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements.Cpu)
				require.Len(t, *bgComp.DeviceConstraints.CapacityRequirements.Cpu, 1)
				bgCPU := (*bgComp.DeviceConstraints.CapacityRequirements.Cpu)[0]
				assert.Equal(t, float32(0.5), bgCPU.Cores)
				require.NotNil(t, bgCPU.Class)
				assert.Equal(t, margoNonStdAPI.LowPower, *bgCPU.Class)
				require.NotNil(t, bgCPU.Type)
				assert.Equal(t, margoNonStdAPI.DeploymentCpuRequirementTypeShared, *bgCPU.Type)
				require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements.Memory)
				require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(t, margoNonStdAPI.MemoryBandwidthAllocation{
					Unit:  margoNonStdAPI.MBps,
					Value: 500,
				}, *bgComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				require.NotNil(t, bgComp.DeviceConstraints.EligibilityRules)
				require.Len(t, *bgComp.DeviceConstraints.EligibilityRules, 1)
			})

			t.Run("ComponentOverrideMergesWorkloadBandwidthAndPreservesEligibilityRules", func(t *testing.T) {
				appPkg := parseTestAppPackageFromFile(t, margotest.ManagersTestdataPath(t, "rt-full-spec-margo.yaml"))

				// Build request overriding best-effort and background components' workload & capacityRequirements
				// (omitting eligibilityRules so package eligibilityRules are retained), while leaving
				// real-time and deadline components as skeleton entries.
				var rtItem, dlItem, beItem, bgItem margoNonStdAPI.DeploymentExecutionProfile_Components_Item
				require.NoError(t, rtItem.FromDeploymentProfileComponent(margoNonStdAPI.DeploymentProfileComponent{
					Name: pc.rtCompName,
				}))
				require.NoError(t, dlItem.FromDeploymentProfileComponent(margoNonStdAPI.DeploymentProfileComponent{
					Name: pc.dlCompName,
				}))

				effClass := margoNonStdAPI.Efficiency
				sharedType := margoNonStdAPI.DeploymentCpuRequirementTypeShared
				beSched := margoNonStdAPI.BestEffort
				require.NoError(t, beItem.FromDeploymentProfileComponent(margoNonStdAPI.DeploymentProfileComponent{
					Name: pc.beCompName,
					Workload: &margoNonStdAPI.Workload{
						Scheduling: &beSched,
						Nice:       p.Ptr(-2),
					},
					DeviceConstraints: &margoNonStdAPI.DeviceConstraints{
						CapacityRequirements: &margoNonStdAPI.CapacityRequirements{
							Cpu: &[]margoNonStdAPI.DeploymentCpuRequirement{
								{
									Name:  p.Ptr(pc.beCompName),
									Cores: 2.0,
									Class: &effClass,
									Type:  &sharedType,
								},
							},
							Memory: &margoNonStdAPI.DeploymentMemoryRequirement{
								Size: "384Mi",
								BandwidthAllocation: &margoNonStdAPI.MemoryBandwidthAllocation{
									Unit:  margoNonStdAPI.MBps,
									Value: 1200,
								},
							},
						},
					},
				}))

				lpClass := margoNonStdAPI.LowPower
				bgSched := margoNonStdAPI.Background
				require.NoError(t, bgItem.FromDeploymentProfileComponent(margoNonStdAPI.DeploymentProfileComponent{
					Name: pc.bgCompName,
					Workload: &margoNonStdAPI.Workload{
						Scheduling: &bgSched,
						Nice:       p.Ptr(15),
					},
					DeviceConstraints: &margoNonStdAPI.DeviceConstraints{
						CapacityRequirements: &margoNonStdAPI.CapacityRequirements{
							Cpu: &[]margoNonStdAPI.DeploymentCpuRequirement{
								{
									Name:  p.Ptr(pc.bgCompName),
									Cores: 1.0,
									Class: &lpClass,
									Type:  &sharedType,
								},
							},
							Memory: &margoNonStdAPI.DeploymentMemoryRequirement{
								Size: "192Mi",
								BandwidthAllocation: &margoNonStdAPI.MemoryBandwidthAllocation{
									Unit:  margoNonStdAPI.Percent,
									Value: 10,
								},
							},
						},
					},
				}))

				overrideParams := margoNonStdAPI.DeploymentParameters{
					"controllerCycleUs": margoNonStdAPI.DeploymentParameterValue{
						Value: 250,
						Targets: []margoNonStdAPI.DeploymentParameterTarget{
							{
								Pointer:    pc.paramPointer,
								Components: []string{pc.rtCompName},
							},
						},
					},
				}

				overrideReq := margoNonStdAPI.ApplicationDeploymentManifestRequest{}
				overrideReq.Metadata.Name = "rt-fullspec-override-" + string(pc.profileType)
				overrideReq.Spec = margoNonStdAPI.ApplicationDeploymentSpec{
					AppPackageRef: struct {
						Id string `json:"id"`
					}{Id: "rt-full-spec-suite"},
					DeviceRef: &margoNonStdAPI.ApplicationDeploymentSpec_DeviceRef{
						Id: p.Ptr(pc.deviceID),
					},
					DeploymentProfile: margoNonStdAPI.DeploymentExecutionProfile{
						Type:       pc.profileType,
						Components: []margoNonStdAPI.DeploymentExecutionProfile_Components_Item{rtItem, dlItem, beItem, bgItem},
					},
					Parameters: &overrideParams,
				}

				resp, err := deployMgr.CreateDeployment(ctx, overrideReq, appPkg)
				require.NoError(t, err)
				require.NotNil(t, resp)
				t.Cleanup(func() {
					if resp != nil && resp.Id != nil {
						_, _ = deployMgr.DeleteDeployment(ctx, *resp.Id)
						_ = deployMgr.ProcessDeploymentEvent(ctx, *resp.Id, EventRemovalSuccess, "cleanup", nil)
					}
				})

				// Verify overridden best-effort component took new workload & MBps bandwidth while keeping package eligibilityRules
				mergedBE := requireMergedComponentByName(t, resp.Spec.DeploymentProfile.Components, pc.beCompName)
				require.NotNil(t, mergedBE.Workload)
				require.NotNil(t, mergedBE.Workload.Scheduling)
				assert.Equal(t, margoNonStdAPI.BestEffort, *mergedBE.Workload.Scheduling)
				require.NotNil(t, mergedBE.Workload.Nice)
				assert.Equal(t, -2, *mergedBE.Workload.Nice)
				require.NotNil(t, mergedBE.DeviceConstraints)
				require.NotNil(t, mergedBE.DeviceConstraints.CapacityRequirements)
				require.NotNil(t, mergedBE.DeviceConstraints.CapacityRequirements.Cpu)
				require.Len(t, *mergedBE.DeviceConstraints.CapacityRequirements.Cpu, 1)
				mergedBECPU := (*mergedBE.DeviceConstraints.CapacityRequirements.Cpu)[0]
				assert.Equal(t, float32(2.0), mergedBECPU.Cores)
				require.NotNil(t, mergedBECPU.Class)
				assert.Equal(t, margoNonStdAPI.Efficiency, *mergedBECPU.Class)
				require.NotNil(t, mergedBECPU.Type)
				assert.Equal(t, margoNonStdAPI.DeploymentCpuRequirementTypeShared, *mergedBECPU.Type)
				require.NotNil(t, mergedBE.DeviceConstraints.CapacityRequirements.Memory)
				assert.Equal(t, "384Mi", mergedBE.DeviceConstraints.CapacityRequirements.Memory.Size)
				require.NotNil(t, mergedBE.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(t, margoNonStdAPI.MemoryBandwidthAllocation{
					Unit:  margoNonStdAPI.MBps,
					Value: 1200,
				}, *mergedBE.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				require.NotNil(t, mergedBE.DeviceConstraints.EligibilityRules,
					"overriding capacityRequirements must preserve component-level eligibilityRules from app package")
				require.Len(t, *mergedBE.DeviceConstraints.EligibilityRules, 1)
				require.NotNil(t, (*mergedBE.DeviceConstraints.EligibilityRules)[0].LabelSelector)
				require.NotEmpty(t, (*mergedBE.DeviceConstraints.EligibilityRules)[0].LabelSelector.MatchExpressions)
				assert.Equal(t, "zone", (*mergedBE.DeviceConstraints.EligibilityRules)[0].LabelSelector.MatchExpressions[0].Key)

				// Verify overridden background component took new workload & percent bandwidth while keeping package eligibilityRules
				mergedBG := requireMergedComponentByName(t, resp.Spec.DeploymentProfile.Components, pc.bgCompName)
				require.NotNil(t, mergedBG.Workload)
				require.NotNil(t, mergedBG.Workload.Scheduling)
				assert.Equal(t, margoNonStdAPI.Background, *mergedBG.Workload.Scheduling)
				require.NotNil(t, mergedBG.Workload.Nice)
				assert.Equal(t, 15, *mergedBG.Workload.Nice)
				require.NotNil(t, mergedBG.DeviceConstraints)
				require.NotNil(t, mergedBG.DeviceConstraints.CapacityRequirements)
				require.NotNil(t, mergedBG.DeviceConstraints.CapacityRequirements.Cpu)
				require.Len(t, *mergedBG.DeviceConstraints.CapacityRequirements.Cpu, 1)
				mergedBGCPU := (*mergedBG.DeviceConstraints.CapacityRequirements.Cpu)[0]
				assert.Equal(t, float32(1.0), mergedBGCPU.Cores)
				require.NotNil(t, mergedBGCPU.Class)
				assert.Equal(t, margoNonStdAPI.LowPower, *mergedBGCPU.Class)
				require.NotNil(t, mergedBG.DeviceConstraints.CapacityRequirements.Memory)
				require.NotNil(t, mergedBG.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(t, margoNonStdAPI.MemoryBandwidthAllocation{
					Unit:  margoNonStdAPI.Percent,
					Value: 10,
				}, *mergedBG.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				require.NotNil(t, mergedBG.DeviceConstraints.EligibilityRules)
				require.Len(t, *mergedBG.DeviceConstraints.EligibilityRules, 1)

				// Verify untouched skeleton components inherited package real-time and deadline specs
				mergedRT := requireMergedComponentByName(t, resp.Spec.DeploymentProfile.Components, pc.rtCompName)
				require.NotNil(t, mergedRT.Workload)
				require.NotNil(t, mergedRT.Workload.Scheduling)
				assert.Equal(t, margoNonStdAPI.RealTime, *mergedRT.Workload.Scheduling)
				require.NotNil(t, mergedRT.Workload.Priority)
				assert.Equal(t, 90, *mergedRT.Workload.Priority)
				mergedDL := requireMergedComponentByName(t, resp.Spec.DeploymentProfile.Components, pc.dlCompName)
				require.NotNil(t, mergedDL.Workload)
				require.NotNil(t, mergedDL.Workload.Scheduling)
				assert.Equal(t, margoNonStdAPI.Deadline, *mergedDL.Workload.Scheduling)
				require.NotNil(t, mergedDL.Workload.Deadline)
				require.NotNil(t, mergedDL.Workload.Deadline.Period)
				assert.Equal(t, 50, *mergedDL.Workload.Deadline.Period)

				// Verify parameter override persisted alongside profile-level RT constraints
				require.NotNil(t, resp.Spec.Parameters)
				assert.EqualValues(t, 250, (*resp.Spec.Parameters)["controllerCycleUs"].Value)
				require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints)
				require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements)
				require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory)
				require.NotNil(t, resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(t, pc.wantProfileBW, *resp.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			})
		})
	}
}
