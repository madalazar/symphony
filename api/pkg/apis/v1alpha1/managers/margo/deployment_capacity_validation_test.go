package margo

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eclipse-symphony/symphony/api/internal/margotest"
	"github.com/eclipse-symphony/symphony/api/pkg/apis/v1alpha1/managers/margo/resourcematcher"
	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	"github.com/margo/sandbox/shared-lib/quantity"
	"github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func assertDeploymentReservedCapacity(
	t *testing.T,
	row *DeploymentDatabaseRow,
	wantIsolatedCores float32,
	wantExclusiveL3Bytes int64,
) {
	t.Helper()
	require.NotNil(t, row)
	parsed, err := resourcematcher.NewResourceMatcher().ParseRequest(&row.DeploymentRequest.Spec.DeploymentProfile)
	require.NoError(t, err)

	var gotIsolatedCores float32
	if parsed.Requirements.Cpu != nil {
		for _, cpu := range *parsed.Requirements.Cpu {
			if cpu.Type != nil && *cpu.Type == sbi.DeploymentCpuRequirementTypeIsolated {
				gotIsolatedCores += cpu.Cores
			}
		}
	}
	assert.Equal(t, wantIsolatedCores, gotIsolatedCores)

	var gotExclusiveL3Bytes int64
	if parsed.Requirements.Cache != nil {
		for _, c := range *parsed.Requirements.Cache {
			if c.Level == sbi.DeploymentCacheRequirementLevelL3 && c.Allocation == sbi.DeploymentCacheRequirementAllocationExclusive && c.Size != nil {
				q, qErr := quantity.Parse(*c.Size)
				require.NoError(t, qErr)
				gotExclusiveL3Bytes += q.Bytes()
			}
		}
	}
	assert.Equal(t, wantExclusiveL3Bytes, gotExclusiveL3Bytes)
}

func TestCreateDeployment_BenchmarkTestPackagesValidation(t *testing.T) {
	ctx := context.Background()

	icorePkg := parseTestAppPackageFromFile(t, margotest.ManagersTestdataPath(t, "rt-benchmark-icore-margo.yaml"))
	iecachePkg := parseTestAppPackageFromFile(t, margotest.ManagersTestdataPath(t, "rt-benchmark-iecache-margo.yaml"))
	iscachePkg := parseTestAppPackageFromFile(t, margotest.ManagersTestdataPath(t, "rt-benchmark-iscache-margo.yaml"))

	t.Run("2.7.A CLI profile-type matching (cli-yaml-gen.sh): helm-only packages match k3s device and are rejected for compose-only device", func(t *testing.T) {
		k3sDev := parseDeviceCapabilitiesFromFile(t, "k3s-device-capabilities.json")
		composeDev := parseDeviceCapabilitiesFromFile(t, "compose-device-capabilities.json")

		for _, tc := range []struct {
			pkg      ApplicationPackage
			fileName string
		}{
			{icorePkg, "rt-benchmark-icore-margo.yaml"},
			{iecachePkg, "rt-benchmark-iecache-margo.yaml"},
			{iscachePkg, "rt-benchmark-iscache-margo.yaml"},
		} {
			pkgPath := margotest.ManagersTestdataPath(t, tc.fileName)
			req, err := generateDeploymentRequestViaCLI(t, *tc.pkg.Description.Id, *tc.pkg.Description.Id, k3sDev.Properties.Id, "helm", pkgPath)
			require.NoError(t, err, "package %s (helm profile) must match k3s device (supportedDeploymentTypes: [helm]) via cli-yaml-gen.sh", *tc.pkg.Description.Id)
			assert.Equal(t, margoNonStdAPI.DeploymentExecutionProfileType("helm"), req.Spec.DeploymentProfile.Type)

			_, err = generateDeploymentRequestViaCLI(t, *tc.pkg.Description.Id, *tc.pkg.Description.Id, composeDev.Properties.Id, "compose", pkgPath)
			require.Error(t, err, "package %s (helm-only profile) must NOT match compose-only device in cli-yaml-gen.sh", *tc.pkg.Description.Id)
			assert.Contains(t, err.Error(), "No strict profile-type match", "CLI error must report profile-type mismatch")
		}
	})

	iecacheBinaryYAML := strings.ReplaceAll(
		string(loadTestdataBytes(t, "rt-benchmark-iecache-margo.yaml")),
		"KB",
		"Ki",
	)
	iscacheBinaryYAML := strings.ReplaceAll(
		string(loadTestdataBytes(t, "rt-benchmark-iscache-margo.yaml")),
		"KB",
		"Ki",
	)

	negativeCases := []struct {
		name             string
		deploymentName   string
		deviceJSONFile   string
		pkg              ApplicationPackage
		wantErrSentinel  error
		wantErrSubstring string
	}{
		{
			name:             "2.7.B rt-benchmark-icore-app fails isolated CPU validation on its target k3s device",
			deploymentName:   "rt-icore-deploy",
			deviceJSONFile:   "k3s-device-capabilities.json",
			pkg:              icorePkg,
			wantErrSentinel:  resourcematcher.ErrInsufficientCapacity,
			wantErrSubstring: "insufficient isolated cpu cores: needs 11.0, device has 2.0 total, 0.0 already allocated, 2.0 remaining",
		},
		{
			name:             "2.7.C rt-benchmark-iecache-app rejects decimal KB cache size with ErrInvalidCapacity on feature/rt resourcematcher",
			deploymentName:   "rt-iecache-deploy",
			deviceJSONFile:   "k3s-device-capabilities.json",
			pkg:              iecachePkg,
			wantErrSentinel:  resourcematcher.ErrInvalidCapacity,
			wantErrSubstring: `invalid cache size for component "caterpillar": invalid quantity "120000KB"`,
		},
		{
			name:             "2.7.D rt-benchmark-iscache-app rejects decimal KB cache size with ErrInvalidCapacity on feature/rt resourcematcher",
			deploymentName:   "rt-iscache-deploy",
			deviceJSONFile:   "k3s-device-capabilities.json",
			pkg:              iscachePkg,
			wantErrSentinel:  resourcematcher.ErrInvalidCapacity,
			wantErrSubstring: `invalid cache size for component "caterpillar": invalid quantity "100000KB"`,
		},
		{
			name:             "2.7.C2 IEC binary exclusive L3 cache request exceeding k3s device capacity fails with ErrInsufficientCapacity",
			deploymentName:   "rt-iecache-binary-deploy",
			deviceJSONFile:   "k3s-device-capabilities.json",
			pkg:              parseTestAppPackageFromYAML(t, iecacheBinaryYAML),
			wantErrSentinel:  resourcematcher.ErrInsufficientCapacity,
			wantErrSubstring: "exclusive cache requested 246272000 bytes exceeds available exclusive l3 cache 63438848 bytes (total 63438848, already allocated 0)",
		},
		{
			name:             "2.7.D2 IEC binary shared L3 cache request exceeding k3s device capacity fails with ErrInsufficientCapacity",
			deploymentName:   "rt-iscache-binary-deploy",
			deviceJSONFile:   "k3s-device-capabilities.json",
			pkg:              parseTestAppPackageFromYAML(t, iscacheBinaryYAML),
			wantErrSentinel:  resourcematcher.ErrInsufficientCapacity,
			wantErrSubstring: "shared cache requested 102400000 bytes exceeds total available l3 cache 63438848 bytes",
		},
		{
			name:           "2.7.C3 IEC binary exclusive L3 cache request exceeding compose device capacity fails with ErrInsufficientCapacity",
			deploymentName: "rt-iecache-compose-deploy",
			deviceJSONFile: "compose-device-capabilities.json",
			pkg: parseTestAppPackageFromYAML(t, strings.Replace(
				iecacheBinaryYAML,
				"type: helm",
				"type: compose",
				1,
			)),
			wantErrSentinel:  resourcematcher.ErrInsufficientCapacity,
			wantErrSubstring: "exclusive cache requested 246272000 bytes exceeds available exclusive l3 cache 235929600 bytes (total 235929600, already allocated 0)",
		},
		{
			name:           "2.7.D3 IEC binary shared L3 cache request exceeding compose device capacity fails with ErrInsufficientCapacity",
			deploymentName: "rt-iscache-compose-deploy",
			deviceJSONFile: "compose-device-capabilities.json",
			pkg: parseTestAppPackageFromYAML(t, strings.Replace(
				strings.Replace(iscacheBinaryYAML, "type: helm", "type: compose", 1),
				"size: 100000Ki",
				"size: 240000Ki",
				1,
			)),
			wantErrSentinel:  resourcematcher.ErrInsufficientCapacity,
			wantErrSubstring: "shared cache requested 245760000 bytes exceeds total available l3 cache 235929600 bytes",
		},
	}

	for _, tc := range negativeCases {
		t.Run(tc.name, func(t *testing.T) {
			deployMgr, _, db := setupTestMargoEnvironment(t, "deployment-manager")
			dev := parseDeviceCapabilitiesFromFile(t, tc.deviceJSONFile)
			deviceID := dev.Properties.Id

			require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
				TargetId:         deviceID,
				TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/" + deviceID,
				OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
				Capabilities:     dev,
			}))

			req, err := buildDeploymentRequestForDevice(tc.deploymentName, tc.pkg, dev)
			require.NoError(t, err)

			resp, err := deployMgr.CreateDeployment(ctx, req, tc.pkg)
			require.Error(t, err)
			assert.Nil(t, resp)
			assert.True(t, errors.Is(err, tc.wantErrSentinel), "expected %v, got: %v", tc.wantErrSentinel, err)
			assert.Contains(t, err.Error(), "resource matching failed for device "+deviceID)
			assert.Contains(t, err.Error(), tc.wantErrSubstring)

			deployments, listErr := db.GetDeploymentsByDevice(ctx, deviceID)
			require.NoError(t, listErr)
			assert.Empty(t, deployments, "rejected deployment must not be persisted in database")
		})
	}
}

func TestCreateDeployment_RTBenchmarkExperimentApp_DeployOnceSucceedsSecondFails(t *testing.T) {
	ctx := context.Background()

	// Load from intra-symphony testdata/rt-benchmark-experiment-margo.yaml
	experimentFixturePath := margotest.ManagersTestdataPath(t, "rt-benchmark-experiment-margo.yaml")
	experimentAppPkg := parseTestAppPackageFromFile(t, experimentFixturePath)

	lifecycleCases := []struct {
		name           string
		deviceJSONFile string
		wantProfile    margoNonStdAPI.DeploymentExecutionProfileType
		deploy1Name    string
		deploy2Name    string
	}{
		{
			name:           "2.7.E K3s device: first Helm deployment of rt-benchmark-experiment-app succeeds, second deployment fails validation",
			deviceJSONFile: "k3s-device-capabilities.json",
			wantProfile:    margoNonStdAPI.DeploymentExecutionProfileType("helm"),
			deploy1Name:    "rt-experiment-helm-1",
			deploy2Name:    "rt-experiment-helm-2",
		},
		{
			name:           "2.7.F Compose device: first Compose deployment of rt-benchmark-experiment-app succeeds, second deployment fails validation",
			deviceJSONFile: "compose-device-capabilities.json",
			wantProfile:    margoNonStdAPI.DeploymentExecutionProfileType("compose"),
			deploy1Name:    "rt-experiment-compose-1",
			deploy2Name:    "rt-experiment-compose-2",
		},
	}

	for _, tc := range lifecycleCases {
		t.Run(tc.name, func(t *testing.T) {
			deployMgr, _, db := setupTestMargoEnvironment(t, "deployment-manager")
			dev := parseDeviceCapabilitiesFromFile(t, tc.deviceJSONFile)
			deviceID := dev.Properties.Id

			require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
				TargetId:         deviceID,
				TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/" + deviceID,
				OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
				Capabilities:     dev,
			}))

			// 1st deployment: matches device -> profile
			req1, err := buildDeploymentRequestForDevice(tc.deploy1Name, experimentAppPkg, dev)
			require.NoError(t, err)
			assert.Equal(t, tc.wantProfile, req1.Spec.DeploymentProfile.Type)

			resp1, err := deployMgr.CreateDeployment(ctx, req1, experimentAppPkg)
			require.NoError(t, err, "first deployment of rt-benchmark-experiment-app must succeed")
			require.NotNil(t, resp1)
			require.NotNil(t, resp1.Id)

			storedRow1, err := db.GetDeployment(ctx, *resp1.Id)
			require.NoError(t, err)
			assertDeploymentReservedCapacity(t, storedRow1, float32(2.0), int64(9216*1024))

			// 2nd deployment of the same package on the same device must fail validation (0.0 isolated cores remaining)
			req2, err := buildDeploymentRequestForDevice(tc.deploy2Name, experimentAppPkg, dev)
			require.NoError(t, err)

			resp2, err := deployMgr.CreateDeployment(ctx, req2, experimentAppPkg)
			require.Error(t, err, "second deployment of rt-benchmark-experiment-app must fail")
			assert.Nil(t, resp2)
			assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity), "expected ErrInsufficientCapacity, got: %v", err)
			assert.Contains(t, err.Error(), "resource matching failed for device "+deviceID)
			assert.Contains(t, err.Error(), "insufficient isolated cpu cores: needs 2.0, device has 2.0 total, 2.0 already allocated, 0.0 remaining")

			// Verify only the first deployment is active in the database
			activeDeps, err := db.GetActiveDeploymentsByDevice(ctx, deviceID)
			require.NoError(t, err)
			require.Len(t, activeDeps, 1)
			assert.Equal(t, *resp1.Id, *activeDeps[0].DeploymentRequest.Id)

			// Deleting the first deployment transitions it to REMOVING, which still retains its reservation until confirmed REMOVED
			deletedResp, err := deployMgr.DeleteDeployment(ctx, *resp1.Id)
			require.NoError(t, err)
			require.NotNil(t, deletedResp.Status)
			require.NotNil(t, deletedResp.Status.State)
			assert.Equal(t, margoNonStdAPI.ApplicationDeploymentStatusState(DeploymentStateRemoving), *deletedResp.Status.State)

			respWhileRemoving, err := deployMgr.CreateDeployment(ctx, req2, experimentAppPkg)
			require.Error(t, err, "deploying while first instance is still REMOVING must fail until removal is confirmed")
			assert.Nil(t, respWhileRemoving)
			assert.True(t, errors.Is(err, resourcematcher.ErrInsufficientCapacity), "expected ErrInsufficientCapacity while REMOVING, got: %v", err)

			// Once the device confirms removal (REMOVED), the reservation is released and deploying again succeeds
			require.NoError(t, deployMgr.ProcessDeploymentEvent(ctx, *resp1.Id, EventRemovalSuccess, "device confirmed removal", nil))

			resp2Retry, err := deployMgr.CreateDeployment(ctx, req2, experimentAppPkg)
			require.NoError(t, err, "re-deploying after removal is confirmed must succeed")
			require.NotNil(t, resp2Retry)
		})
	}
}

func TestCLIYamlGenScriptIntegration_HelmAndCompose(t *testing.T) {
	margotest.RequireSiblingPath(t, "sandbox", "scripts", "easy-cli", "cli-instances.sh")
	margotest.RequireSiblingPath(t, "sandbox", "scripts", "easy-cli", "cli-yaml-gen.sh")

	ctx := context.Background()
	margoFixturePath := margotest.ManagersTestdataPath(t, "rt-benchmark-experiment-margo.yaml")

	cliCases := []struct {
		name              string
		deviceJSONFile    string
		profileType       string
		wantComponents    int
		wantCatName       string
		wantCyclicName    string
		wantCyclicPeriod  int
		wantCyclicPointer string
	}{
		{
			name:              "2.7.G cli-yaml-gen.sh generate_instance_yaml_from_oci (helm) produces valid request deployed by DeploymentManager",
			deviceJSONFile:    "k3s-device-capabilities.json",
			profileType:       "helm",
			wantComponents:    3,
			wantCatName:       "caterpillar",
			wantCyclicName:    "cyclictest",
			wantCyclicPeriod:  16,
			wantCyclicPointer: "cyclictest.threads",
		},
		{
			name:              "2.7.H cli-yaml-gen.sh generate_instance_yaml_from_oci (compose) produces valid request deployed by DeploymentManager",
			deviceJSONFile:    "compose-device-capabilities.json",
			profileType:       "compose",
			wantComponents:    3,
			wantCatName:       "caterpillar_compose",
			wantCyclicName:    "cyclictest_compose",
			wantCyclicPeriod:  25,
			wantCyclicPointer: "CYCLICTEST_THREADS",
		},
	}

	for _, tc := range cliCases {
		t.Run(tc.name, func(t *testing.T) {
			// Parse a fresh appPkg per subtest so MergeWithAppPackage's in-place
			// parameter map mutation in one subtest cannot leak into the next.
			appPkg := parseTestAppPackageFromFile(t, margoFixturePath)
			deployMgr, _, db := setupTestMargoEnvironment(t, "cli-yaml-gen-test")
			dev := parseDeviceCapabilitiesFromFile(t, tc.deviceJSONFile)
			deviceID := dev.Properties.Id

			require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
				TargetId:         deviceID,
				TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/" + deviceID,
				OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
				Capabilities:     dev,
			}))

			// Exercise get_supported_deployments_for_device from cli-instances.sh against DeviceListResp
			deviceList := margoNonStdAPI.DeviceListResp{
				Items: []margoNonStdAPI.DeviceManifestResp{
					{
						Id:       &deviceID,
						Metadata: margoNonStdAPI.Metadata{Name: deviceID},
						Spec:     margoNonStdAPI.DeviceSpec{Capabilities: dev},
						State:    margoNonStdAPI.DeviceState{Onboard: margoNonStdAPI.DeviceOnboardStatusONBOARDED},
					},
				},
			}
			supportedCSV, err := resolveSupportedDeploymentsViaCLIScript(t, deviceID, deviceList)
			require.NoError(t, err, "get_supported_deployments_for_device in cli-instances.sh must succeed")
			assert.Equal(t, tc.profileType, supportedCSV)

			// Exercise generate_instance_yaml_from_oci from cli-yaml-gen.sh
			cliReq, err := generateDeploymentRequestViaCLI(
				t,
				"rt-benchmark-experiment-suite",
				*appPkg.Description.Id,
				deviceID,
				supportedCSV,
				margoFixturePath,
			)
			require.NoError(t, err)

			// Verify raw CLI-generated request BEFORE CreateDeployment merges package defaults
			assert.Equal(t, "rt-benchmark-experiment-suite-instance", cliReq.Metadata.Name)
			assert.Equal(t, margoNonStdAPI.DeploymentExecutionProfileType(tc.profileType), cliReq.Spec.DeploymentProfile.Type)
			require.Len(t, cliReq.Spec.DeploymentProfile.Components, tc.wantComponents)
			require.NotNil(t, cliReq.Spec.DeploymentProfile.DeviceConstraints, "cli-yaml-gen.sh must include profile deviceConstraints")
			require.NotNil(t, cliReq.Spec.Parameters, "cli-yaml-gen.sh must include filtered parameters")

			// Verify raw CLI output matches Go reference builder semantically (comparing typed components, constraints, and parameters)
			expectedReq, err := buildDeploymentRequestForDevice(cliReq.Metadata.Name, appPkg, dev)
			require.NoError(t, err)
			assert.Equal(t, expectedReq.Metadata, cliReq.Metadata)
			assert.Equal(t, expectedReq.Spec.AppPackageRef, cliReq.Spec.AppPackageRef)
			require.NotNil(t, cliReq.Spec.DeviceRef)
			require.NotNil(t, cliReq.Spec.DeviceRef.Id)
			assert.Equal(t, *expectedReq.Spec.DeviceRef.Id, *cliReq.Spec.DeviceRef.Id)
			assert.Equal(t, expectedReq.Spec.DeploymentProfile.Type, cliReq.Spec.DeploymentProfile.Type)
			assert.Equal(t, expectedReq.Spec.DeploymentProfile.DeviceConstraints, cliReq.Spec.DeploymentProfile.DeviceConstraints)
			assert.Equal(t, expectedReq.Spec.Parameters, cliReq.Spec.Parameters)
			require.Len(t, cliReq.Spec.DeploymentProfile.Components, len(expectedReq.Spec.DeploymentProfile.Components))
			for i := range cliReq.Spec.DeploymentProfile.Components {
				cliComp, cErr := cliReq.Spec.DeploymentProfile.Components[i].AsDeploymentProfileComponent()
				require.NoError(t, cErr)
				expComp, eErr := expectedReq.Spec.DeploymentProfile.Components[i].AsDeploymentProfileComponent()
				require.NoError(t, eErr)
				assert.Equal(t, expComp, cliComp, "raw cli-yaml-gen.sh component[%d] must match expected component before MergeWithAppPackage", i)
			}

			// Explicitly assert raw CLI component constraints, eligibilityRules, workload, and filtered parameter targets
			var rawCatComp, rawCyclicComp *margoNonStdAPI.DeploymentProfileComponent
			for i := range cliReq.Spec.DeploymentProfile.Components {
				comp, compErr := cliReq.Spec.DeploymentProfile.Components[i].AsDeploymentProfileComponent()
				require.NoError(t, compErr)
				switch comp.Name {
				case tc.wantCatName:
					rawCatComp = &comp
				case tc.wantCyclicName:
					rawCyclicComp = &comp
				}
			}
			require.NotNil(t, rawCatComp, "raw CLI output must contain %s component", tc.wantCatName)
			require.NotNil(t, rawCatComp.DeviceConstraints, "raw CLI output must preserve component deviceConstraints")
			require.NotNil(t, rawCatComp.DeviceConstraints.EligibilityRules, "raw CLI output must preserve component eligibilityRules")
			require.NotEmpty(t, *rawCatComp.DeviceConstraints.EligibilityRules)

			require.NotNil(t, rawCyclicComp, "raw CLI output must contain %s component", tc.wantCyclicName)
			require.NotNil(t, rawCyclicComp.Workload, "raw CLI output must preserve component RT workload")
			require.NotNil(t, rawCyclicComp.Workload.Scheduling)
			assert.Equal(t, margoNonStdAPI.RealTime, *rawCyclicComp.Workload.Scheduling)
			require.NotNil(t, rawCyclicComp.Workload.Deadline)
			assert.Equal(t, tc.wantCyclicPeriod, *rawCyclicComp.Workload.Deadline.Period)

			threadsParam, exists := (*cliReq.Spec.Parameters)["cyclictestThreads"]
			require.True(t, exists, "raw CLI output must include cyclictestThreads parameter")
			require.Len(t, threadsParam.Targets, 1, "raw CLI output must filter parameter targets to matching profile components")
			assert.Equal(t, tc.wantCyclicPointer, threadsParam.Targets[0].Pointer)
			assert.Equal(t, []string{tc.wantCyclicName}, threadsParam.Targets[0].Components)

			resp, err := deployMgr.CreateDeployment(ctx, cliReq, appPkg)
			require.NoError(t, err, "CreateDeployment with real cli-yaml-gen.sh output must succeed")
			require.NotNil(t, resp)
			require.NotNil(t, resp.Id)

			storedRow, err := db.GetDeployment(ctx, *resp.Id)
			require.NoError(t, err)
			assertDeploymentReservedCapacity(t, storedRow, float32(2.0), int64(9216*1024))

			// Verify desired state SBI manifest has eligibilityRules and workload preserved
			sbiManifest := storedRow.DesiredState.AppDeploymentManifest
			assert.Equal(t, sbi.DeviceIdWithAsterisk(deviceID), sbiManifest.Metadata.DeviceId)
			require.Len(t, sbiManifest.Spec.DeploymentProfile.Components, tc.wantComponents)

			var sbiCat, sbiCyclic *sbi.ApplicationDeploymentProfileComponent
			for i := range sbiManifest.Spec.DeploymentProfile.Components {
				c := &sbiManifest.Spec.DeploymentProfile.Components[i]
				switch c.Name {
				case tc.wantCatName:
					sbiCat = c
				case tc.wantCyclicName:
					sbiCyclic = c
				}
			}
			require.NotNil(t, sbiCat)
			require.NotNil(t, sbiCat.DeviceConstraints)
			require.NotNil(t, sbiCat.DeviceConstraints.EligibilityRules, "SBI manifest must preserve component eligibilityRules")
			require.NotNil(t, sbiCyclic)
			require.NotNil(t, sbiCyclic.Workload, "SBI manifest must preserve component workload")
			assert.Equal(t, sbi.RealTime, *sbiCyclic.Workload.Scheduling)
		})
	}
}
