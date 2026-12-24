package margo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/eclipse-symphony/symphony/api/internal/margotest"
	powerfulYaml "github.com/ghodss/yaml"
	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	"github.com/margo/sandbox/shared-lib/archive"
	"github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBundleSerializationAndExtraction(t *testing.T) {
	appPkg := setupTestAppPackage(t)
	ctx := context.Background()

	deployMgr, bundleMgr, db := setupTestMargoEnvironment(t, "bundle-test")

	deviceId := "helm-device-bundle-01"
	helmDev := buildEligibilityDevice(deviceId, sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm)
	require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
		TargetId:         deviceId,
		TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/" + deviceId,
		OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
		Capabilities:     helmDev,
	}))

	helmReq, err := buildDeploymentRequestForDevice("rt-bundle-helm-deploy", appPkg, helmDev)
	require.NoError(t, err)

	createdDeployment, err := deployMgr.CreateDeployment(ctx, helmReq, appPkg)
	require.NoError(t, err)
	require.NotNil(t, createdDeployment)

	// Rebuild bundle synchronously
	err = bundleMgr.rebuildTheBundleForDevice(ctx, deviceId)
	require.NoError(t, err, "rebuildTheBundleForDevice should succeed")

	bundleRow, err := db.GetDeploymentBundle(ctx, deviceId)
	require.NoError(t, err)
	require.NotNil(t, bundleRow)
	require.NotEmpty(t, bundleRow.ArchivePath)
	require.NotNil(t, bundleRow.Manifest.Bundle)
	require.NotNil(t, bundleRow.Manifest.Bundle.Digest)

	// Register immediate cleanup of archive file in /tmp
	t.Cleanup(func() {
		_ = os.Remove(bundleRow.ArchivePath)
	})

	expectedDigest := *bundleRow.Manifest.Bundle.Digest
	require.NotEmpty(t, expectedDigest)

	// Read generated .tar.gz bundle bytes
	bundleBytes, err := os.ReadFile(bundleRow.ArchivePath)
	require.NoError(t, err)

	// Extract and verify digest using Sandbox's archive.NewExtractor
	extractor := archive.NewExtractor(bundleBytes)
	require.NoError(t, extractor.VerifyBundleDigest(expectedDigest),
		"bundle archive SHA256 digest must match manifest digest via archive.Extractor.VerifyBundleDigest")

	entries, err := extractor.Extract()
	require.NoError(t, err, "archive.NewExtractor must unpack .tar.gz without error")
	require.NotEmpty(t, entries)

	expectedFileName := fmt.Sprintf("%s.yaml", *createdDeployment.Id)
	yamlData, exists := entries[expectedFileName]
	require.True(t, exists, "archive must contain %s", expectedFileName)

	// Convert YAML to JSON directly using powerfulYaml
	jsonBytes, err := powerfulYaml.YAMLToJSON(yamlData)
	require.NoError(t, err, "powerfulYaml.YAMLToJSON must succeed")

	var sandboxDeployment sbi.AppDeploymentManifest
	err = powerfulYaml.Unmarshal(jsonBytes, &sandboxDeployment)
	require.NoError(t, err, "unmarshaling into sbi.AppDeploymentManifest must succeed")

	assert.Equal(t, "rt-bundle-helm-deploy", sandboxDeployment.Metadata.Name)
	assert.Equal(t, sbi.DeviceIdWithAsterisk(deviceId), sandboxDeployment.Metadata.DeviceId)

	// Verify profile-level memory & storage constraints
	require.NotNil(t, sandboxDeployment.Spec.DeploymentProfile.DeviceConstraints)
	require.NotNil(t, sandboxDeployment.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements)
	require.NotNil(t, sandboxDeployment.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory)
	assert.Equal(t, "1024Mi", sandboxDeployment.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Memory.Size)
	require.NotNil(t, sandboxDeployment.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Storage)
	assert.Equal(t, "2Gi", *sandboxDeployment.Spec.DeploymentProfile.DeviceConstraints.CapacityRequirements.Storage)

	// Find all 3 components
	var extractedCat, extractedCyclic, extractedStress *sbi.ApplicationDeploymentProfileComponent
	for i := range sandboxDeployment.Spec.DeploymentProfile.Components {
		comp := &sandboxDeployment.Spec.DeploymentProfile.Components[i]
		switch comp.Name {
		case "caterpillar":
			extractedCat = comp
		case "cyclictest":
			extractedCyclic = comp
		case "stressng":
			extractedStress = comp
		}
	}

	require.NotNil(t, extractedCat, "caterpillar component must exist in extracted manifest")
	require.NotNil(t, extractedCat.DeviceConstraints)
	require.NotNil(t, extractedCat.DeviceConstraints.CapacityRequirements)
	require.NotNil(t, extractedCat.DeviceConstraints.CapacityRequirements.Cpu)
	require.Len(t, *extractedCat.DeviceConstraints.CapacityRequirements.Cpu, 1)
	catCPU := (*extractedCat.DeviceConstraints.CapacityRequirements.Cpu)[0]
	assert.Equal(t, float32(1), catCPU.Cores)
	require.NotNil(t, catCPU.Type)
	assert.Equal(t, sbi.DeploymentCpuRequirementTypeIsolated, *catCPU.Type)

	require.NotNil(t, extractedCat.DeviceConstraints.CapacityRequirements.Cache)
	require.Len(t, *extractedCat.DeviceConstraints.CapacityRequirements.Cache, 1)
	catCache := (*extractedCat.DeviceConstraints.CapacityRequirements.Cache)[0]
	assert.Equal(t, sbi.DeploymentCacheRequirementLevelL3, catCache.Level)
	assert.Equal(t, sbi.DeploymentCacheRequirementAllocationExclusive, catCache.Allocation)
	require.NotNil(t, catCache.Size)
	assert.Equal(t, "9216Ki", *catCache.Size)

	// Verify caterpillar eligibilityRules survived into the bundle
	require.NotNil(t, extractedCat.DeviceConstraints.EligibilityRules, "caterpillar eligibilityRules must survive into extracted bundle")
	require.Len(t, *extractedCat.DeviceConstraints.EligibilityRules, 1)
	require.NotNil(t, (*extractedCat.DeviceConstraints.EligibilityRules)[0].PropertySelector)
	assert.Len(t, (*extractedCat.DeviceConstraints.EligibilityRules)[0].PropertySelector.MatchExpressions, 2)

	require.NotNil(t, extractedCyclic, "cyclictest component must exist in extracted manifest")
	require.NotNil(t, extractedCyclic.DeviceConstraints)
	require.NotNil(t, extractedCyclic.DeviceConstraints.CapacityRequirements)
	require.NotNil(t, extractedCyclic.DeviceConstraints.CapacityRequirements.Cpu)
	require.Len(t, *extractedCyclic.DeviceConstraints.CapacityRequirements.Cpu, 1)
	assert.Equal(t, float32(1), (*extractedCyclic.DeviceConstraints.CapacityRequirements.Cpu)[0].Cores)
	require.NotNil(t, extractedCyclic.DeviceConstraints.EligibilityRules, "cyclictest eligibilityRules must survive into extracted bundle")

	require.NotNil(t, extractedCyclic.Workload)
	require.NotNil(t, extractedCyclic.Workload.Scheduling)
	assert.Equal(t, sbi.RealTime, *extractedCyclic.Workload.Scheduling)
	require.NotNil(t, extractedCyclic.Workload.Priority)
	assert.Equal(t, 95, *extractedCyclic.Workload.Priority)
	require.NotNil(t, extractedCyclic.Workload.Nice)
	assert.Equal(t, 10, *extractedCyclic.Workload.Nice)
	require.NotNil(t, extractedCyclic.Workload.Deadline)
	require.NotNil(t, extractedCyclic.Workload.Deadline.Deadline)
	assert.Equal(t, 10, *extractedCyclic.Workload.Deadline.Deadline)
	require.NotNil(t, extractedCyclic.Workload.Deadline.Period)
	assert.Equal(t, 16, *extractedCyclic.Workload.Deadline.Period)
	require.NotNil(t, extractedCyclic.Workload.Deadline.Runtime)
	assert.Equal(t, 5, *extractedCyclic.Workload.Deadline.Runtime)

	require.NotNil(t, extractedStress, "stressng component must exist in extracted manifest")
	assert.Equal(t, "oci://harbor.machine:8443/library/stressng", extractedStress.Properties.Repository)
	assert.Nil(t, extractedStress.DeviceConstraints, "stressng component should not have deviceConstraints")
	assert.Nil(t, extractedStress.Workload, "stressng component should not have RT workload")
}

func requireSBIComponentByName(
	t *testing.T,
	components []sbi.ApplicationDeploymentProfileComponent,
	name string,
) *sbi.ApplicationDeploymentProfileComponent {
	t.Helper()
	for i := range components {
		if components[i].Name == name {
			return &components[i]
		}
	}
	t.Fatalf("SBI component %q not found in extracted deployment manifest", name)
	return nil
}

func sha256Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestDeploymentBundle_FullRTSpecRoundTrip_HelmAndCompose(t *testing.T) {
	ctx := context.Background()

	profileCases := []struct {
		name               string
		deviceID           string
		deploymentName     string
		deviceDeployType   sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes
		reqProfileType     margoNonStdAPI.DeploymentExecutionProfileType
		wantSBIProfileType sbi.AppDeploymentProfileType
		wantProfileBW      sbi.MemoryBandwidthAllocation
		wantProfileStore   string
		wantDeployTypeRule string
		rtCompName         string
		dlCompName         string
		beCompName         string
		bgCompName         string
	}{
		{
			name:               "Helm",
			deviceID:           "helm-fullspec-bundle-01",
			deploymentName:     "rt-fullspec-bundle-helm",
			deviceDeployType:   sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm,
			reqProfileType:     margoNonStdAPI.DeploymentExecutionProfileType("helm"),
			wantSBIProfileType: sbi.AppDeploymentProfileTypeHelm,
			wantProfileBW:      sbi.MemoryBandwidthAllocation{Unit: sbi.Percent, Value: 40},
			wantProfileStore:   "4Gi",
			wantDeployTypeRule: "helm",
			rtCompName:         "rt-controller",
			dlCompName:         "dl-scheduler",
			beCompName:         "be-telemetry",
			bgCompName:         "bg-archiver",
		},
		{
			name:               "Compose",
			deviceID:           "compose-fullspec-bundle-01",
			deploymentName:     "rt-fullspec-bundle-compose",
			deviceDeployType:   sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesCompose,
			reqProfileType:     margoNonStdAPI.DeploymentExecutionProfileType("compose"),
			wantSBIProfileType: sbi.AppDeploymentProfileTypeCompose,
			wantProfileBW:      sbi.MemoryBandwidthAllocation{Unit: sbi.MBps, Value: 4800},
			wantProfileStore:   "2Gi",
			wantDeployTypeRule: "compose",
			rtCompName:         "rt_controller_compose",
			dlCompName:         "dl_scheduler_compose",
			beCompName:         "be_telemetry_compose",
			bgCompName:         "bg_archiver_compose",
		},
	}

	for _, pc := range profileCases {
		t.Run(pc.name, func(t *testing.T) {
			appPkg := parseTestAppPackageFromFile(t, margotest.ManagersTestdataPath(t, "rt-full-spec-margo.yaml"))
			deployMgr, bundleMgr, db := setupTestMargoEnvironment(t, PublishGroupName("bundle-fullspec-"+pc.name))

			dev := buildFullSpecRTDevice(pc.deviceID, pc.deviceDeployType)
			require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
				TargetId:         pc.deviceID,
				TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/" + pc.deviceID,
				OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
				Capabilities:     dev,
			}))

			// Use skeleton request so CreateDeployment exercises MergeWithAppPackage,
			// resourcematcher validation, and SBI conversion before bundle packaging.
			req, err := buildSkeletonDeploymentRequest(
				pc.deploymentName,
				"rt-full-spec-suite",
				pc.deviceID,
				pc.reqProfileType,
				[]string{pc.rtCompName, pc.dlCompName, pc.beCompName, pc.bgCompName},
			)
			require.NoError(t, err)

			createdDeployment, err := deployMgr.CreateDeployment(ctx, req, appPkg)
			require.NoError(t, err)
			require.NotNil(t, createdDeployment)
			require.NotNil(t, createdDeployment.Id)

			require.NoError(t, bundleMgr.rebuildTheBundleForDevice(ctx, pc.deviceID))

			bundleRow, err := db.GetDeploymentBundle(ctx, pc.deviceID)
			require.NoError(t, err)
			require.NotNil(t, bundleRow)
			require.NotEmpty(t, bundleRow.ArchivePath)
			t.Cleanup(func() {
				_ = os.Remove(bundleRow.ArchivePath)
			})

			require.NotNil(t, bundleRow.Manifest.Bundle)
			require.NotNil(t, bundleRow.Manifest.Bundle.Digest)
			expectedArchiveDigest := *bundleRow.Manifest.Bundle.Digest
			require.NotEmpty(t, expectedArchiveDigest)

			// Verify archive SHA256 digest via both independent hash and Sandbox's archive.Extractor
			bundleBytes, err := os.ReadFile(bundleRow.ArchivePath)
			require.NoError(t, err)
			assert.Equal(t, expectedArchiveDigest, sha256Digest(bundleBytes),
				"tar.gz bundle SHA256 digest must match bundle manifest digest")

			extractor := archive.NewExtractor(bundleBytes)
			require.NoError(t, extractor.VerifyBundleDigest(expectedArchiveDigest))

			entries, err := extractor.Extract()
			require.NoError(t, err)
			expectedFileName := fmt.Sprintf("%s.yaml", *createdDeployment.Id)
			yamlData, exists := entries[expectedFileName]
			require.True(t, exists, "archive must contain %s", expectedFileName)

			// Verify per-deployment manifest SHA256 digest and byte-for-byte match with stored RawYAML
			require.Len(t, bundleRow.Manifest.Deployments, 1)
			depRef := bundleRow.Manifest.Deployments[0]
			assert.Equal(t, *createdDeployment.Id, depRef.DeploymentId)
			assert.Equal(t, depRef.Digest, sha256Digest(yamlData),
				"extracted deployment YAML SHA256 digest must match manifest deployments[].digest")

			storedRow, err := db.GetDeployment(ctx, *createdDeployment.Id)
			require.NoError(t, err)
			assert.Equal(t, storedRow.DesiredState.RawYAML, yamlData,
				"extracted archive YAML bytes must match persisted DesiredState.RawYAML")

			// Strictly deserialize extracted YAML into Sandbox SBI AppDeploymentManifest
			jsonBytes, err := powerfulYaml.YAMLToJSON(yamlData)
			require.NoError(t, err)
			var extracted sbi.AppDeploymentManifest
			require.NoError(t, json.Unmarshal(jsonBytes, &extracted))

			assert.Equal(t, pc.deploymentName, extracted.Metadata.Name)
			assert.Equal(t, sbi.DeviceIdWithAsterisk(pc.deviceID), extracted.Metadata.DeviceId)
			assert.Equal(t, "rt-full-spec-suite", extracted.Spec.ApplicationId)
			assert.Equal(t, pc.wantSBIProfileType, extracted.Spec.DeploymentProfile.Type)

			// Profile-level memory bandwidthAllocation, storage, and eligibilityRules
			profDC := extracted.Spec.DeploymentProfile.DeviceConstraints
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
			require.Len(t, (*profDC.EligibilityRules)[0].PropertySelector.MatchExpressions, 2)
			require.NotNil(t, (*profDC.EligibilityRules)[0].PropertySelector.MatchExpressions[0].Values)
			assert.Equal(t, []interface{}{pc.wantDeployTypeRule}, *(*profDC.EligibilityRules)[0].PropertySelector.MatchExpressions[0].Values)

			require.Len(t, extracted.Spec.DeploymentProfile.Components, 4)

			// 1. real-time component
			rtComp := requireSBIComponentByName(t, extracted.Spec.DeploymentProfile.Components, pc.rtCompName)
			require.NotNil(t, rtComp.Workload)
			require.NotNil(t, rtComp.Workload.Scheduling)
			assert.Equal(t, sbi.RealTime, *rtComp.Workload.Scheduling)
			require.NotNil(t, rtComp.Workload.Priority)
			assert.Equal(t, 90, *rtComp.Workload.Priority)
			assert.Nil(t, rtComp.Workload.Nice)
			assert.Nil(t, rtComp.Workload.Deadline)

			require.NotNil(t, rtComp.DeviceConstraints)
			require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Cpu)
			require.Len(t, *rtComp.DeviceConstraints.CapacityRequirements.Cpu, 1)
			rtCPU := (*rtComp.DeviceConstraints.CapacityRequirements.Cpu)[0]
			require.NotNil(t, rtCPU.Name)
			assert.Equal(t, pc.rtCompName, *rtCPU.Name)
			assert.Equal(t, float32(1), rtCPU.Cores)
			require.NotNil(t, rtCPU.Class)
			assert.Equal(t, sbi.DeploymentCpuRequirementClassPerformance, *rtCPU.Class)
			require.NotNil(t, rtCPU.Type)
			assert.Equal(t, sbi.DeploymentCpuRequirementTypeIsolated, *rtCPU.Type)
			require.NotNil(t, rtCPU.Architectures)
			assert.Equal(t, []sbi.DeploymentCpuRequirementArchitectures{
				sbi.DeploymentCpuRequirementArchitecturesAmd64,
			}, *rtCPU.Architectures)

			require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Cache)
			require.Len(t, *rtComp.DeviceConstraints.CapacityRequirements.Cache, 1)
			rtCache := (*rtComp.DeviceConstraints.CapacityRequirements.Cache)[0]
			assert.Equal(t, sbi.DeploymentCacheRequirementLevelL3, rtCache.Level)
			assert.Equal(t, sbi.DeploymentCacheRequirementAllocationExclusive, rtCache.Allocation)
			require.NotNil(t, rtCache.Size)
			assert.Equal(t, "4096Ki", *rtCache.Size)

			require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Memory)
			assert.Equal(t, "512Mi", rtComp.DeviceConstraints.CapacityRequirements.Memory.Size)
			require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			assert.Equal(t, sbi.MemoryBandwidthAllocation{
				Unit:  sbi.Percent,
				Value: 35,
			}, *rtComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)

			require.NotNil(t, rtComp.DeviceConstraints.EligibilityRules)
			require.Len(t, *rtComp.DeviceConstraints.EligibilityRules, 1)
			rtRule := (*rtComp.DeviceConstraints.EligibilityRules)[0]
			require.NotNil(t, rtRule.PropertySelector)
			require.Len(t, rtRule.PropertySelector.MatchExpressions, 2)
			assert.Equal(t, "/workload/schedulingTypes", rtRule.PropertySelector.MatchExpressions[1].Key)
			require.NotNil(t, rtRule.PropertySelector.MatchExpressions[1].Values)
			assert.Equal(t, []interface{}{"real-time"}, *rtRule.PropertySelector.MatchExpressions[1].Values)
			require.NotNil(t, rtRule.LabelSelector)
			require.Len(t, rtRule.LabelSelector.MatchExpressions, 1)
			assert.Equal(t, "rt-tier", rtRule.LabelSelector.MatchExpressions[0].Key)
			require.NotNil(t, rtRule.LabelSelector.MatchExpressions[0].Values)
			assert.Equal(t, []interface{}{"critical"}, *rtRule.LabelSelector.MatchExpressions[0].Values)

			// 2. deadline component
			dlComp := requireSBIComponentByName(t, extracted.Spec.DeploymentProfile.Components, pc.dlCompName)
			require.NotNil(t, dlComp.Workload)
			require.NotNil(t, dlComp.Workload.Scheduling)
			assert.Equal(t, sbi.Deadline, *dlComp.Workload.Scheduling)
			assert.Nil(t, dlComp.Workload.Priority)
			assert.Nil(t, dlComp.Workload.Nice)
			require.NotNil(t, dlComp.Workload.Deadline)
			require.NotNil(t, dlComp.Workload.Deadline.Deadline)
			require.NotNil(t, dlComp.Workload.Deadline.Period)
			require.NotNil(t, dlComp.Workload.Deadline.Runtime)
			assert.Equal(t, 20, *dlComp.Workload.Deadline.Deadline)
			assert.Equal(t, 50, *dlComp.Workload.Deadline.Period)
			assert.Equal(t, 8, *dlComp.Workload.Deadline.Runtime)

			require.NotNil(t, dlComp.DeviceConstraints)
			require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements.Cpu)
			require.Len(t, *dlComp.DeviceConstraints.CapacityRequirements.Cpu, 1)
			dlCPU := (*dlComp.DeviceConstraints.CapacityRequirements.Cpu)[0]
			require.NotNil(t, dlCPU.Architectures)
			assert.Equal(t, []sbi.DeploymentCpuRequirementArchitectures{
				sbi.DeploymentCpuRequirementArchitecturesAmd64,
				sbi.DeploymentCpuRequirementArchitecturesArm64,
			}, *dlCPU.Architectures)
			require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements.Cache)
			require.Len(t, *dlComp.DeviceConstraints.CapacityRequirements.Cache, 1)
			dlCache := (*dlComp.DeviceConstraints.CapacityRequirements.Cache)[0]
			assert.Equal(t, sbi.DeploymentCacheRequirementLevelL3, dlCache.Level)
			assert.Equal(t, sbi.DeploymentCacheRequirementAllocationShared, dlCache.Allocation)
			require.NotNil(t, dlCache.Size)
			assert.Equal(t, "2048Ki", *dlCache.Size)
			require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements.Memory)
			require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			assert.Equal(t, sbi.MemoryBandwidthAllocation{
				Unit:  sbi.MBps,
				Value: 2400,
			}, *dlComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			require.NotNil(t, dlComp.DeviceConstraints.EligibilityRules)
			require.Len(t, *dlComp.DeviceConstraints.EligibilityRules, 1)
			dlRule := (*dlComp.DeviceConstraints.EligibilityRules)[0]
			require.NotNil(t, dlRule.PropertySelector)
			require.NotEmpty(t, dlRule.PropertySelector.MatchExpressions)
			require.NotNil(t, dlRule.PropertySelector.MatchExpressions[0].Values)
			assert.Equal(t, []interface{}{"deadline"}, *dlRule.PropertySelector.MatchExpressions[0].Values)

			// 3. best-effort component + efficiency/shared CPU + percent bandwidth + property & label selectors
			beComp := requireSBIComponentByName(t, extracted.Spec.DeploymentProfile.Components, pc.beCompName)
			require.NotNil(t, beComp.Workload)
			require.NotNil(t, beComp.Workload.Scheduling)
			assert.Equal(t, sbi.BestEffort, *beComp.Workload.Scheduling)
			require.NotNil(t, beComp.Workload.Nice)
			assert.Equal(t, 5, *beComp.Workload.Nice)
			assert.Nil(t, beComp.Workload.Priority)
			assert.Nil(t, beComp.Workload.Deadline)

			require.NotNil(t, beComp.DeviceConstraints)
			require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements.Cpu)
			require.Len(t, *beComp.DeviceConstraints.CapacityRequirements.Cpu, 1)
			beCPU := (*beComp.DeviceConstraints.CapacityRequirements.Cpu)[0]
			assert.Equal(t, float32(1.5), beCPU.Cores)
			require.NotNil(t, beCPU.Class)
			assert.Equal(t, sbi.DeploymentCpuRequirementClassEfficiency, *beCPU.Class)
			require.NotNil(t, beCPU.Type)
			assert.Equal(t, sbi.DeploymentCpuRequirementTypeShared, *beCPU.Type)
			require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements.Memory)
			require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			assert.Equal(t, sbi.MemoryBandwidthAllocation{
				Unit:  sbi.Percent,
				Value: 15,
			}, *beComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			require.NotNil(t, beComp.DeviceConstraints.EligibilityRules)
			require.Len(t, *beComp.DeviceConstraints.EligibilityRules, 1)
			beRule := (*beComp.DeviceConstraints.EligibilityRules)[0]
			require.NotNil(t, beRule.PropertySelector)
			require.NotNil(t, beRule.LabelSelector)
			require.NotEmpty(t, beRule.LabelSelector.MatchExpressions)
			assert.Equal(t, "zone", beRule.LabelSelector.MatchExpressions[0].Key)
			require.NotNil(t, beRule.LabelSelector.MatchExpressions[0].Values)
			assert.Equal(t, []interface{}{"edge-cell-a"}, *beRule.LabelSelector.MatchExpressions[0].Values)

			// 4. background component + low-power/shared CPU + MBps bandwidth + eligibilityRules
			bgComp := requireSBIComponentByName(t, extracted.Spec.DeploymentProfile.Components, pc.bgCompName)
			require.NotNil(t, bgComp.Workload)
			require.NotNil(t, bgComp.Workload.Scheduling)
			assert.Equal(t, sbi.Background, *bgComp.Workload.Scheduling)
			require.NotNil(t, bgComp.Workload.Nice)
			assert.Equal(t, 19, *bgComp.Workload.Nice)
			assert.Nil(t, bgComp.Workload.Priority)
			assert.Nil(t, bgComp.Workload.Deadline)

			require.NotNil(t, bgComp.DeviceConstraints)
			require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements.Cpu)
			require.Len(t, *bgComp.DeviceConstraints.CapacityRequirements.Cpu, 1)
			bgCPU := (*bgComp.DeviceConstraints.CapacityRequirements.Cpu)[0]
			assert.Equal(t, float32(0.5), bgCPU.Cores)
			require.NotNil(t, bgCPU.Class)
			assert.Equal(t, sbi.DeploymentCpuRequirementClassLowPower, *bgCPU.Class)
			require.NotNil(t, bgCPU.Type)
			assert.Equal(t, sbi.DeploymentCpuRequirementTypeShared, *bgCPU.Type)
			require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements.Memory)
			require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			assert.Equal(t, sbi.MemoryBandwidthAllocation{
				Unit:  sbi.MBps,
				Value: 500,
			}, *bgComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			require.NotNil(t, bgComp.DeviceConstraints.EligibilityRules)
			require.Len(t, *bgComp.DeviceConstraints.EligibilityRules, 1)
			bgRule := (*bgComp.DeviceConstraints.EligibilityRules)[0]
			require.NotNil(t, bgRule.PropertySelector)
			require.NotEmpty(t, bgRule.PropertySelector.MatchExpressions)
			require.NotNil(t, bgRule.PropertySelector.MatchExpressions[0].Values)
			assert.Equal(t, []interface{}{"background"}, *bgRule.PropertySelector.MatchExpressions[0].Values)
		})
	}
}
