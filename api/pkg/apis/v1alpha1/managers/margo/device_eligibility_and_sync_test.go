package margo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	powerfulYaml "github.com/ghodss/yaml"
	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	"github.com/margo/sandbox/shared-lib/archive"
	"github.com/margo/sandbox/shared-lib/constraints"
	p "github.com/margo/sandbox/shared-lib/pointers"
	"github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// extractComponentCapacityRequirements helper matching sandbox/poc/device/agent/deployment.go
func extractComponentCapacityRequirements(
	component sbi.ApplicationDeploymentProfileComponent,
) *sbi.CapacityRequirements {
	if component.DeviceConstraints != nil && component.DeviceConstraints.CapacityRequirements != nil {
		return component.DeviceConstraints.CapacityRequirements
	}
	return nil
}

// unpackDeploymentManifestFromBundle builds the .tar.gz deployment bundle for deviceID via
// DeploymentBundleManager, verifies its SHA256 digest and unpacks it via sandbox/shared-lib/archive,
// and unmarshals the extracted <deploymentID>.yaml into an sbi.AppDeploymentManifest.
func unpackDeploymentManifestFromBundle(
	t *testing.T,
	ctx context.Context,
	bundleMgr *DeploymentBundleManager,
	db *MargoDatabase,
	deviceID string,
	deploymentID string,
) sbi.AppDeploymentManifest {
	t.Helper()

	require.NoError(t, bundleMgr.rebuildTheBundleForDevice(ctx, deviceID))

	bundleRow, err := db.GetDeploymentBundle(ctx, deviceID)
	require.NoError(t, err)
	require.NotNil(t, bundleRow)
	require.NotEmpty(t, bundleRow.ArchivePath)
	t.Cleanup(func() {
		_ = os.Remove(bundleRow.ArchivePath)
	})

	require.NotNil(t, bundleRow.Manifest.Bundle)
	require.NotNil(t, bundleRow.Manifest.Bundle.Digest)
	expectedDigest := *bundleRow.Manifest.Bundle.Digest
	require.NotEmpty(t, expectedDigest)

	bundleBytes, err := os.ReadFile(bundleRow.ArchivePath)
	require.NoError(t, err)

	extractor := archive.NewExtractor(bundleBytes)
	require.NoError(t, extractor.VerifyBundleDigest(expectedDigest))

	entries, err := extractor.Extract()
	require.NoError(t, err)

	expectedFileName := fmt.Sprintf("%s.yaml", deploymentID)
	yamlData, exists := entries[expectedFileName]
	require.True(t, exists, "bundle archive for device %s must contain %s", deviceID, expectedFileName)

	jsonBytes, err := powerfulYaml.YAMLToJSON(yamlData)
	require.NoError(t, err)

	var manifest sbi.AppDeploymentManifest
	require.NoError(t, json.Unmarshal(jsonBytes, &manifest))
	return manifest
}

func buildCustomEligibilityDevice(
	id string,
	deploymentType sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes,
	isolatedCores float32,
	l3CacheSize string,
	memorySize string,
) *sbi.DeviceCapabilitiesManifest {
	dev := buildRTTestDevice(id, "Industrial Edge", "RT-Test-Node", "SN-RT-999")
	if isolatedCores > 0 {
		withRTTestCPU(
			dev,
			sbi.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
			sbi.DeviceCapabilitiesManifestPropertiesCpusClassPerformance,
			sbi.DeviceCapabilitiesManifestPropertiesCpusTypeIsolated,
			isolatedCores,
			3000.0,
			5000.0,
		)
	} else {
		withRTTestCPU(
			dev,
			sbi.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
			sbi.DeviceCapabilitiesManifestPropertiesCpusClassPerformance,
			sbi.DeviceCapabilitiesManifestPropertiesCpusTypeShared,
			8.0,
			3000.0,
			5000.0,
		)
	}
	if l3CacheSize != "" {
		withRTTestCache(
			dev,
			sbi.DeviceCapabilitiesManifestPropertiesCacheLevelL3,
			[]sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
				sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
				sbi.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
			},
			l3CacheSize,
		)
	}
	withRTTestMemory(dev, memorySize, nil)
	dev.Properties.Storage = p.Ptr("64Gi")
	dev.Properties.SupportedDeploymentTypes = &[]sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes{
		deploymentType,
	}
	dev.Properties.SupportedRuntimes = &[]sbi.DeviceCapabilitiesManifestPropertiesSupportedRuntimes{
		sbi.DeviceCapabilitiesManifestPropertiesSupportedRuntimesOci,
	}
	return dev
}

func TestDeviceEligibility_HelmAndCompose(t *testing.T) {
	appPkg := setupTestAppPackage(t)
	ctx := context.Background()

	deployMgr, bundleMgr, db := setupTestMargoEnvironment(t, "eligibility-test")

	helmTargetDevice := buildEligibilityDevice("helm-target-device", sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm)
	composeTargetDevice := buildEligibilityDevice("compose-target-device", sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesCompose)

	require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
		TargetId:         "helm-target-device",
		TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/helm-target-device",
		OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
		Capabilities:     helmTargetDevice,
	}))
	require.NoError(t, db.UpsertDevice(ctx, DeviceDatabaseRow{
		TargetId:         "compose-target-device",
		TargetSpiffeId:   "spiffe://margo.org/margo/wfm/symphony-01/client/compose-target-device",
		OnboardingStatus: margoNonStdAPI.DeviceOnboardStatusONBOARDED,
		Capabilities:     composeTargetDevice,
	}))

	// 1. Create Helm deployment
	helmReq, err := buildDeploymentRequestForDevice("rt-benchmark-helm-instance", appPkg, helmTargetDevice)
	require.NoError(t, err)
	helmResp, err := deployMgr.CreateDeployment(ctx, helmReq, appPkg)
	require.NoError(t, err)
	require.NotNil(t, helmResp)
	require.NotNil(t, helmResp.Id)

	// 2. Create Compose deployment
	composeReq, err := buildDeploymentRequestForDevice("rt-benchmark-compose-instance", appPkg, composeTargetDevice)
	require.NoError(t, err)
	composeResp, err := deployMgr.CreateDeployment(ctx, composeReq, appPkg)
	require.NoError(t, err)
	require.NotNil(t, composeResp)
	require.NotNil(t, composeResp.Id)

	// 3. Package both deployments into .tar.gz bundles and unpack via sandbox/shared-lib/archive
	helmDeploymentManifest := unpackDeploymentManifestFromBundle(t, ctx, bundleMgr, db, "helm-target-device", *helmResp.Id)
	composeDeploymentManifest := unpackDeploymentManifestFromBundle(t, ctx, bundleMgr, db, "compose-target-device", *composeResp.Id)

	// Build test devices for eligibility matrix evaluation
	helmDevice := buildEligibilityDevice("helm-device-01", sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm)
	composeDevice := buildEligibilityDevice("compose-device-01", sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesCompose)

	engine := constraints.New()

	// --- 2.6 Eligibility Matrix Evaluation (against unpacked .tar.gz bundle manifests) ---

	t.Run("2.6.A Helm Profile on Helm Device -> Eligible", func(t *testing.T) {
		catComp := requireSBIComponentByName(t, helmDeploymentManifest.Spec.DeploymentProfile.Components, "caterpillar")
		eligible, reason, err := engine.IsDeviceEligible(helmDevice, catComp.DeviceConstraints)
		require.NoError(t, err)
		assert.True(t, eligible, "caterpillar component must be eligible on helm device, reason: %s", reason)

		eligible, reason, err = engine.IsDeviceEligible(helmDevice, helmDeploymentManifest.Spec.DeploymentProfile.DeviceConstraints)
		require.NoError(t, err)
		assert.True(t, eligible, "helm profile must be eligible on helm device, reason: %s", reason)
	})

	t.Run("2.6.B Compose Profile on Helm Device -> Ineligible", func(t *testing.T) {
		cyclicComp := requireSBIComponentByName(t, composeDeploymentManifest.Spec.DeploymentProfile.Components, "cyclictest_compose")
		eligible, reason, err := engine.IsDeviceEligible(helmDevice, cyclicComp.DeviceConstraints)
		require.NoError(t, err)
		assert.False(t, eligible, "compose component must NOT be eligible on helm device")
		assert.NotEmpty(t, reason, "ineligibility reason should be populated")
	})

	t.Run("2.6.C Compose Profile on Compose Device -> Eligible", func(t *testing.T) {
		cyclicComp := requireSBIComponentByName(t, composeDeploymentManifest.Spec.DeploymentProfile.Components, "cyclictest_compose")
		eligible, reason, err := engine.IsDeviceEligible(composeDevice, cyclicComp.DeviceConstraints)
		require.NoError(t, err)
		assert.True(t, eligible, "cyclictest_compose component must be eligible on compose device, reason: %s", reason)

		catComp := requireSBIComponentByName(t, composeDeploymentManifest.Spec.DeploymentProfile.Components, "caterpillar_compose")
		eligible, reason, err = engine.IsDeviceEligible(composeDevice, catComp.DeviceConstraints)
		require.NoError(t, err)
		assert.True(t, eligible, "caterpillar_compose component must be eligible on compose device, reason: %s", reason)

		eligible, reason, err = engine.IsDeviceEligible(composeDevice, composeDeploymentManifest.Spec.DeploymentProfile.DeviceConstraints)
		require.NoError(t, err)
		assert.True(t, eligible, "compose profile must be eligible on compose device, reason: %s", reason)
	})

	t.Run("2.6.D Helm Profile on Compose Device -> Ineligible", func(t *testing.T) {
		catComp := requireSBIComponentByName(t, helmDeploymentManifest.Spec.DeploymentProfile.Components, "caterpillar")
		eligible, reason, err := engine.IsDeviceEligible(composeDevice, catComp.DeviceConstraints)
		require.NoError(t, err)
		assert.False(t, eligible, "helm component must NOT be eligible on compose device")
		assert.NotEmpty(t, reason, "ineligibility reason should be populated")
	})

	t.Run("2.6.G Client-side IsDeviceEligible rejects insufficient RT capacity on Helm and Compose devices", func(t *testing.T) {
		capacityProfiles := []struct {
			name           string
			deploymentType sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes
			manifest       sbi.AppDeploymentManifest
			catCompName    string
		}{
			{
				name:           "Helm",
				deploymentType: sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm,
				manifest:       helmDeploymentManifest,
				catCompName:    "caterpillar",
			},
			{
				name:           "Compose",
				deploymentType: sbi.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesCompose,
				manifest:       composeDeploymentManifest,
				catCompName:    "caterpillar_compose",
			},
		}

		for _, prof := range capacityProfiles {
			t.Run(prof.name, func(t *testing.T) {
				catComp := requireSBIComponentByName(t, prof.manifest.Spec.DeploymentProfile.Components, prof.catCompName)
				profileConstraints := prof.manifest.Spec.DeploymentProfile.DeviceConstraints

				t.Run("InsufficientIsolatedCPUCores", func(t *testing.T) {
					dev := buildCustomEligibilityDevice("low-cpu-"+prof.name, prof.deploymentType, 0.5, "9216Ki", "1024Mi")
					eligible, reason, err := engine.IsDeviceEligible(dev, catComp.DeviceConstraints)
					require.NoError(t, err)
					assert.False(t, eligible, "%s device with 0.5 isolated cores must be ineligible for 1-core requirement", prof.name)
					assert.Contains(t, reason, "cpu requirement not fulfilled")
				})

				t.Run("InsufficientExclusiveL3Cache", func(t *testing.T) {
					dev := buildCustomEligibilityDevice("low-l3-"+prof.name, prof.deploymentType, 8.0, "4096Ki", "1024Mi")
					eligible, reason, err := engine.IsDeviceEligible(dev, catComp.DeviceConstraints)
					require.NoError(t, err)
					assert.False(t, eligible, "%s device with 4096Ki L3 cache must be ineligible for 9216Ki exclusive L3 requirement", prof.name)
					assert.Contains(t, reason, "cache requirement not fulfilled")
				})

				t.Run("InsufficientMemory", func(t *testing.T) {
					dev := buildCustomEligibilityDevice("low-mem-"+prof.name, prof.deploymentType, 8.0, "9216Ki", "256Mi")
					eligible, reason, err := engine.IsDeviceEligible(dev, profileConstraints)
					require.NoError(t, err)
					assert.False(t, eligible, "%s device with 256Mi memory must be ineligible for 1024Mi memory requirement", prof.name)
					assert.Contains(t, reason, "mem requirement not fulfilled")
				})
			})
		}
	})

	// --- Component Constraint Extraction Validation (matching sandbox/poc/device/agent/deployment.go extractComponentCapacityRequirements) ---

	t.Run("2.6.E Component Capacity Extraction (Helm Caterpillar & Cyclictest)", func(t *testing.T) {
		catComp := requireSBIComponentByName(t, helmDeploymentManifest.Spec.DeploymentProfile.Components, "caterpillar")
		catCaps := extractComponentCapacityRequirements(*catComp)
		require.NotNil(t, catCaps, "caterpillar capacity requirements must be extracted")
		require.NotNil(t, catCaps.Cpu)
		require.Len(t, *catCaps.Cpu, 1)
		assert.Equal(t, float32(1), (*catCaps.Cpu)[0].Cores)
		require.NotNil(t, (*catCaps.Cpu)[0].Type)
		assert.Equal(t, sbi.DeploymentCpuRequirementTypeIsolated, *(*catCaps.Cpu)[0].Type)

		require.NotNil(t, catCaps.Cache)
		require.Len(t, *catCaps.Cache, 1)
		assert.Equal(t, sbi.DeploymentCacheRequirementLevelL3, (*catCaps.Cache)[0].Level)
		assert.Equal(t, sbi.DeploymentCacheRequirementAllocationExclusive, (*catCaps.Cache)[0].Allocation)
		require.NotNil(t, (*catCaps.Cache)[0].Size)
		assert.Equal(t, "9216Ki", *(*catCaps.Cache)[0].Size)

		cyclicComp := requireSBIComponentByName(t, helmDeploymentManifest.Spec.DeploymentProfile.Components, "cyclictest")
		cyclicCaps := extractComponentCapacityRequirements(*cyclicComp)
		require.NotNil(t, cyclicCaps, "cyclictest capacity requirements must be extracted")
		require.NotNil(t, cyclicCaps.Cpu)
		require.Len(t, *cyclicCaps.Cpu, 1)
		assert.Equal(t, float32(1), (*cyclicCaps.Cpu)[0].Cores)
		require.NotNil(t, (*cyclicCaps.Cpu)[0].Type)
		assert.Equal(t, sbi.DeploymentCpuRequirementTypeIsolated, *(*cyclicCaps.Cpu)[0].Type)
	})

	t.Run("2.6.F Component Workload & Cache Extraction (Compose Cyclictest & Caterpillar)", func(t *testing.T) {
		cyclicComp := requireSBIComponentByName(t, composeDeploymentManifest.Spec.DeploymentProfile.Components, "cyclictest_compose")
		require.NotNil(t, cyclicComp.Workload, "cyclictest_compose workload must be extracted")
		require.NotNil(t, cyclicComp.Workload.Scheduling)
		assert.Equal(t, sbi.RealTime, *cyclicComp.Workload.Scheduling)
		require.NotNil(t, cyclicComp.Workload.Priority)
		assert.Equal(t, 95, *cyclicComp.Workload.Priority)
		require.NotNil(t, cyclicComp.Workload.Deadline)
		require.NotNil(t, cyclicComp.Workload.Deadline.Deadline)
		require.NotNil(t, cyclicComp.Workload.Deadline.Period)
		require.NotNil(t, cyclicComp.Workload.Deadline.Runtime)
		assert.Equal(t, 10, *cyclicComp.Workload.Deadline.Deadline)
		assert.Equal(t, 25, *cyclicComp.Workload.Deadline.Period)
		assert.Equal(t, 5, *cyclicComp.Workload.Deadline.Runtime)

		catComp := requireSBIComponentByName(t, composeDeploymentManifest.Spec.DeploymentProfile.Components, "caterpillar_compose")
		catCaps := extractComponentCapacityRequirements(*catComp)
		require.NotNil(t, catCaps, "caterpillar_compose capacity requirements must be extracted")
		require.NotNil(t, catCaps.Cache)
		require.Len(t, *catCaps.Cache, 1)
		assert.Equal(t, sbi.DeploymentCacheRequirementLevelL3, (*catCaps.Cache)[0].Level)
		assert.Equal(t, sbi.DeploymentCacheRequirementAllocationExclusive, (*catCaps.Cache)[0].Allocation)
	})
}
