package margo

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/eclipse-symphony/symphony/api/internal/margotest"
	"github.com/eclipse-symphony/symphony/api/pkg/apis/v1alpha1/model"
	margoNonStdAPI "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v2"
)

type rawMargoYAML struct {
	ID       string `yaml:"id"`
	Metadata struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	} `yaml:"metadata"`
	DeploymentProfiles []rawDeploymentProfile `yaml:"deploymentProfiles"`
}

type rawDeploymentProfile struct {
	Type              string                `yaml:"type"`
	ID                string                `yaml:"id"`
	Components        []rawComponent        `yaml:"components"`
	DeviceConstraints *rawDeviceConstraints `yaml:"deviceConstraints"`
}

type rawComponent struct {
	Name              string                `yaml:"name"`
	Workload          *rawWorkload          `yaml:"workload"`
	DeviceConstraints *rawDeviceConstraints `yaml:"deviceConstraints"`
}

type rawWorkload struct {
	Scheduling *string      `yaml:"scheduling"`
	Priority   *int         `yaml:"priority"`
	Nice       *int         `yaml:"nice"`
	Deadline   *rawDeadline `yaml:"deadline"`
}

type rawDeadline struct {
	Deadline *int `yaml:"deadline"`
	Period   *int `yaml:"period"`
	Runtime  *int `yaml:"runtime"`
}

type rawDeviceConstraints struct {
	CapacityRequirements *rawCapacityRequirements `yaml:"capacityRequirements"`
	EligibilityRules     []rawEligibilityRule     `yaml:"eligibilityRules"`
}

type rawCapacityRequirements struct {
	CPU     []rawCPU   `yaml:"cpu"`
	Cache   []rawCache `yaml:"cache"`
	Memory  *rawMemory `yaml:"memory"`
	Storage *string    `yaml:"storage"`
}

type rawCPU struct {
	Name          *string  `yaml:"name"`
	Cores         float32  `yaml:"cores"`
	Class         *string  `yaml:"class"`
	Type          *string  `yaml:"type"`
	Architectures []string `yaml:"architectures"`
}

type rawCache struct {
	Level      string  `yaml:"level"`
	Allocation string  `yaml:"allocation"`
	Size       *string `yaml:"size"`
}

type rawMemoryBandwidthAllocation struct {
	Unit  string `yaml:"unit"`
	Value int    `yaml:"value"`
}

type rawMemory struct {
	Size                string                        `yaml:"size"`
	BandwidthAllocation *rawMemoryBandwidthAllocation `yaml:"bandwidthAllocation"`
}

type rawEligibilityRule struct {
	PropertySelector *rawSelector `yaml:"propertySelector"`
	LabelSelector    *rawSelector `yaml:"labelSelector"`
}

type rawSelector struct {
	MatchExpressions []rawMatchExpression `yaml:"matchExpressions"`
}

type rawMatchExpression struct {
	Key      string `yaml:"key"`
	Operator string `yaml:"operator"`
	Values   []any  `yaml:"values"`
}

func loadRawMargoYAML(t *testing.T, path string) rawMargoYAML {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err, "must read %s", path)

	var raw rawMargoYAML
	require.NoError(t, yaml.Unmarshal(data, &raw), "must unmarshal raw YAML from %s", path)
	return raw
}

func discoverTestdataYAMLs(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(margotest.ManagersTestdataPath(t, "*.yaml"))
	require.NoError(t, err)
	require.NotEmpty(t, files, "testdata must contain at least one YAML file")
	return files
}

func TestTestdataMatchesWorkspaceArtefacts(t *testing.T) {
	margotest.RequireSiblingPath(t, "sandbox", "poc", "tests", "artefacts")

	pkgPairs := []struct {
		fixtureName string
		artefactDir string
	}{
		{"rt-benchmark-experiment-margo.yaml", "rt-benchmark-experiment-app"},
		{"rt-benchmark-icore-margo.yaml", "rt-benchmark-icore-app"},
		{"rt-benchmark-iecache-margo.yaml", "rt-benchmark-iecache-app"},
		{"rt-benchmark-iscache-margo.yaml", "rt-benchmark-iscache-app"},
	}

	for _, pkgPair := range pkgPairs {
		t.Run(pkgPair.artefactDir, func(t *testing.T) {
			artefactPath := margotest.RequireSiblingPath(
				t,
				"sandbox", "poc", "tests", "artefacts", pkgPair.artefactDir, "margo-package", "margo.yaml",
			)
			fixturePkg := parseTestAppPackageFromFile(t, margotest.ManagersTestdataPath(t, pkgPair.fixtureName))
			artefactPkg := parseTestAppPackageFromFile(t, artefactPath)
			assert.Equal(t, fixturePkg.Description, artefactPkg.Description,
				"testdata/%s must stay in sync with sandbox/poc/tests/artefacts/%s/margo-package/margo.yaml",
				pkgPair.fixtureName, pkgPair.artefactDir)
		})
	}
}

func TestAppPkgParsing_AllTestdata(t *testing.T) {
	for _, yamlPath := range discoverTestdataYAMLs(t) {
		t.Run(filepath.Base(yamlPath), func(t *testing.T) {
			expected := loadRawMargoYAML(t, yamlPath)
			appPkg := parseTestAppPackageFromFile(t, yamlPath)
			appDesc := appPkg.Description
			require.NotNil(t, appDesc)
			assert.NotNil(t, appPkg.Resources)

			require.NotNil(t, appDesc.Id)
			assert.Equal(t, expected.ID, *appDesc.Id)
			assert.Equal(t, expected.Metadata.Name, appDesc.Metadata.Name)
			assert.Equal(t, expected.Metadata.Version, appDesc.Metadata.Version)
			require.Len(t, appDesc.DeploymentProfiles, len(expected.DeploymentProfiles))

			for _, expProfile := range expected.DeploymentProfiles {
				t.Run(expProfile.Type, func(t *testing.T) {
					profile := requireProfileByType(t, appDesc, margoNonStdAPI.AppDeploymentProfileType(expProfile.Type))
					require.Len(t, profile.Components, len(expProfile.Components))
					assertDeviceConstraintsMatch(t, profile.DeviceConstraints, expProfile.DeviceConstraints)

					for _, expComp := range expProfile.Components {
						comp := requireComponentByName(t, profile, expComp.Name)
						assertWorkloadMatch(t, comp.Workload, expComp.Workload)
						assertDeviceConstraintsMatch(t, comp.DeviceConstraints, expComp.DeviceConstraints)
					}
				})
			}
		})
	}
}

func TestMargoTransformer_AllTestdata(t *testing.T) {
	transformer := NewMargoTransformer()

	for _, yamlPath := range discoverTestdataYAMLs(t) {
		t.Run(filepath.Base(yamlPath), func(t *testing.T) {
			appPkg := parseTestAppPackageFromFile(t, yamlPath)
			appDesc := appPkg.Description
			require.NotNil(t, appDesc)
			require.NotNil(t, appDesc.Id)

			catalog, solution, solutionContainer, err := transformer.AppPackageToSymphonyObjects(
				context.Background(),
				AppPackageDatabaseRow{
					PackageRequest: appPkg.Package,
					AppDescription: appDesc,
				},
				appPkg.Resources,
			)
			require.NoError(t, err, "AppPackageToSymphonyObjects must succeed")
			require.NotNil(t, catalog)
			require.NotNil(t, solution)
			require.NotNil(t, solutionContainer)

			expectedName := *appDesc.Id + "-v-" + appDesc.Metadata.Version
			assert.Equal(t, expectedName, catalog.ObjectMeta.Name)
			assert.Equal(t, expectedName, solution.ObjectMeta.Name)
			assert.Equal(t, expectedName, solutionContainer.ObjectMeta.Name)
			assert.Equal(t, strconv.Itoa(len(appDesc.DeploymentProfiles)), solution.Spec.Metadata["profileCount"])

			expectedTotalComponents := 0
			for _, profile := range appDesc.DeploymentProfiles {
				expectedTotalComponents += len(profile.Components)
				expectedType := expectedSymphonyComponentType(t, profile.Type)

				for _, rawComp := range profile.Components {
					comp, err := rawComp.AsApplicationDeploymentProfileComponent()
					require.NoError(t, err)
					solComp := requireSolutionComponentByName(t, solution.Spec.Components, comp.Name)
					assert.Equal(t, expectedType, solComp.Type)
				}
			}
			require.Len(t, solution.Spec.Components, expectedTotalComponents)
		})
	}
}

func expectedSymphonyComponentType(t *testing.T, profileType margoNonStdAPI.AppDeploymentProfileType) string {
	t.Helper()
	switch profileType {
	case margoNonStdAPI.AppDeploymentProfileTypeHelm:
		return "helm.v3"
	case margoNonStdAPI.AppDeploymentProfileTypeCompose:
		return "compose"
	default:
		t.Fatalf("unexpected deployment profile type %q", profileType)
		return ""
	}
}

func requireProfileByType(t *testing.T, appDesc *margoNonStdAPI.AppDescription, profileType margoNonStdAPI.AppDeploymentProfileType) margoNonStdAPI.AppDeploymentProfile {
	t.Helper()
	for _, profile := range appDesc.DeploymentProfiles {
		if profile.Type == profileType {
			return profile
		}
	}
	t.Fatalf("deployment profile of type %q not found", profileType)
	return margoNonStdAPI.AppDeploymentProfile{}
}

func requireComponentByName(t *testing.T, profile margoNonStdAPI.AppDeploymentProfile, name string) margoNonStdAPI.ApplicationDeploymentProfileComponent {
	t.Helper()
	for _, raw := range profile.Components {
		comp, err := raw.AsApplicationDeploymentProfileComponent()
		require.NoError(t, err)
		if comp.Name == name {
			return comp
		}
	}
	t.Fatalf("component %q not found in profile %s", name, profile.Type)
	return margoNonStdAPI.ApplicationDeploymentProfileComponent{}
}

func requireSolutionComponentByName(t *testing.T, components []model.ComponentSpec, name string) model.ComponentSpec {
	t.Helper()
	for _, comp := range components {
		if comp.Name == name {
			return comp
		}
	}
	t.Fatalf("solution component %q not found", name)
	return model.ComponentSpec{}
}

func assertWorkloadMatch(t *testing.T, actual *margoNonStdAPI.Workload, expected *rawWorkload) {
	t.Helper()
	if expected == nil {
		assert.Nil(t, actual)
		return
	}
	require.NotNil(t, actual)

	if expected.Scheduling != nil {
		require.NotNil(t, actual.Scheduling)
		assert.Equal(t, margoNonStdAPI.WorkloadSchedulingType(*expected.Scheduling), *actual.Scheduling)
	}
	if expected.Priority != nil {
		require.NotNil(t, actual.Priority)
		assert.Equal(t, *expected.Priority, *actual.Priority)
	}
	if expected.Nice != nil {
		require.NotNil(t, actual.Nice)
		assert.Equal(t, *expected.Nice, *actual.Nice)
	}
	if expected.Deadline != nil {
		require.NotNil(t, actual.Deadline)
		if expected.Deadline.Deadline != nil {
			require.NotNil(t, actual.Deadline.Deadline)
			assert.Equal(t, *expected.Deadline.Deadline, *actual.Deadline.Deadline)
		}
		if expected.Deadline.Period != nil {
			require.NotNil(t, actual.Deadline.Period)
			assert.Equal(t, *expected.Deadline.Period, *actual.Deadline.Period)
		}
		if expected.Deadline.Runtime != nil {
			require.NotNil(t, actual.Deadline.Runtime)
			assert.Equal(t, *expected.Deadline.Runtime, *actual.Deadline.Runtime)
		}
	}
}

func assertDeviceConstraintsMatch(t *testing.T, actual *margoNonStdAPI.DeviceConstraints, expected *rawDeviceConstraints) {
	t.Helper()
	if expected == nil {
		assert.Nil(t, actual)
		return
	}
	require.NotNil(t, actual)

	if expected.CapacityRequirements != nil {
		require.NotNil(t, actual.CapacityRequirements)
		assertCPUsMatch(t, actual.CapacityRequirements.Cpu, expected.CapacityRequirements.CPU)
		assertCachesMatch(t, actual.CapacityRequirements.Cache, expected.CapacityRequirements.Cache)

		if expected.CapacityRequirements.Memory != nil {
			require.NotNil(t, actual.CapacityRequirements.Memory)
			assert.Equal(t, expected.CapacityRequirements.Memory.Size, actual.CapacityRequirements.Memory.Size)
			if expected.CapacityRequirements.Memory.BandwidthAllocation != nil {
				require.NotNil(t, actual.CapacityRequirements.Memory.BandwidthAllocation)
				assert.Equal(
					t,
					margoNonStdAPI.MemoryBandwidthAllocationUnit(expected.CapacityRequirements.Memory.BandwidthAllocation.Unit),
					actual.CapacityRequirements.Memory.BandwidthAllocation.Unit,
				)
				assert.Equal(
					t,
					expected.CapacityRequirements.Memory.BandwidthAllocation.Value,
					actual.CapacityRequirements.Memory.BandwidthAllocation.Value,
				)
			} else {
				assert.Nil(t, actual.CapacityRequirements.Memory.BandwidthAllocation)
			}
		}
		if expected.CapacityRequirements.Storage != nil {
			require.NotNil(t, actual.CapacityRequirements.Storage)
			assert.Equal(t, *expected.CapacityRequirements.Storage, *actual.CapacityRequirements.Storage)
		}
	}

	if len(expected.EligibilityRules) > 0 {
		require.NotNil(t, actual.EligibilityRules)
		require.Len(t, *actual.EligibilityRules, len(expected.EligibilityRules))
		for i, expRule := range expected.EligibilityRules {
			actRule := (*actual.EligibilityRules)[i]
			assertSelectorMatch(t, actRule.PropertySelector, expRule.PropertySelector)
			assertSelectorMatch(t, actRule.LabelSelector, expRule.LabelSelector)
		}
	}
}

func assertSelectorMatch(t *testing.T, actual *margoNonStdAPI.Selector, expected *rawSelector) {
	t.Helper()
	if expected == nil {
		assert.Nil(t, actual)
		return
	}
	require.NotNil(t, actual)
	require.Len(t, actual.MatchExpressions, len(expected.MatchExpressions))
	for j, expExpr := range expected.MatchExpressions {
		actExpr := actual.MatchExpressions[j]
		assert.Equal(t, expExpr.Key, actExpr.Key)
		assert.Equal(t, margoNonStdAPI.MatchExpressionOperator(expExpr.Operator), actExpr.Operator)
		if expExpr.Values != nil {
			require.NotNil(t, actExpr.Values)
			assert.Equal(t, expExpr.Values, *actExpr.Values)
		}
	}
}

func assertCPUsMatch(t *testing.T, actual *[]margoNonStdAPI.DeploymentCpuRequirement, expected []rawCPU) {
	t.Helper()
	if len(expected) == 0 {
		return
	}
	require.NotNil(t, actual)
	require.Len(t, *actual, len(expected))
	for i, expCPU := range expected {
		actCPU := (*actual)[i]
		assert.Equal(t, expCPU.Cores, actCPU.Cores)
		if expCPU.Name != nil {
			require.NotNil(t, actCPU.Name)
			assert.Equal(t, *expCPU.Name, *actCPU.Name)
		}
		if expCPU.Class != nil {
			require.NotNil(t, actCPU.Class)
			assert.Equal(t, margoNonStdAPI.DeploymentCpuRequirementClass(*expCPU.Class), *actCPU.Class)
		}
		if expCPU.Type != nil {
			require.NotNil(t, actCPU.Type)
			assert.Equal(t, margoNonStdAPI.DeploymentCpuRequirementType(*expCPU.Type), *actCPU.Type)
		}
		if len(expCPU.Architectures) > 0 {
			require.NotNil(t, actCPU.Architectures)
			wantArchs := make([]margoNonStdAPI.DeploymentCpuRequirementArchitectures, len(expCPU.Architectures))
			for j, arch := range expCPU.Architectures {
				wantArchs[j] = margoNonStdAPI.DeploymentCpuRequirementArchitectures(arch)
			}
			assert.Equal(t, wantArchs, *actCPU.Architectures)
		}
	}
}

func assertCachesMatch(t *testing.T, actual *[]margoNonStdAPI.DeploymentCacheRequirement, expected []rawCache) {
	t.Helper()
	if len(expected) == 0 {
		return
	}
	require.NotNil(t, actual)
	require.Len(t, *actual, len(expected))
	for i, expCache := range expected {
		actCache := (*actual)[i]
		assert.Equal(t, margoNonStdAPI.DeploymentCacheRequirementLevel(expCache.Level), actCache.Level)
		assert.Equal(t, margoNonStdAPI.DeploymentCacheRequirementAllocation(expCache.Allocation), actCache.Allocation)
		if expCache.Size != nil {
			assert.Equal(t, *expCache.Size, actCache.Size)
		}
	}
}

func TestRTManifest_FullSpecParsingAndTransformation(t *testing.T) {
	appPkg := parseTestAppPackageFromFile(t, margotest.ManagersTestdataPath(t, "rt-full-spec-margo.yaml"))
	appDesc := appPkg.Description
	require.NotNil(t, appDesc)
	require.NotNil(t, appDesc.Id)
	assert.Equal(t, "rt-full-spec-suite", *appDesc.Id)
	assert.Equal(t, "RT Full Spec Suite", appDesc.Metadata.Name)
	assert.Equal(t, "1.0.0", appDesc.Metadata.Version)
	require.Len(t, appDesc.DeploymentProfiles, 2)

	profileSpecs := []struct {
		profileType      margoNonStdAPI.AppDeploymentProfileType
		wantProfileBW    margoNonStdAPI.MemoryBandwidthAllocation
		wantProfileStore string
		wantDeployType   string
		rtCompName       string
		dlCompName       string
		beCompName       string
		bgCompName       string
	}{
		{
			profileType:      margoNonStdAPI.AppDeploymentProfileTypeHelm,
			wantProfileBW:    margoNonStdAPI.MemoryBandwidthAllocation{Unit: margoNonStdAPI.Percent, Value: 40},
			wantProfileStore: "4Gi",
			wantDeployType:   "helm",
			rtCompName:       "rt-controller",
			dlCompName:       "dl-scheduler",
			beCompName:       "be-telemetry",
			bgCompName:       "bg-archiver",
		},
		{
			profileType:      margoNonStdAPI.AppDeploymentProfileTypeCompose,
			wantProfileBW:    margoNonStdAPI.MemoryBandwidthAllocation{Unit: margoNonStdAPI.MBps, Value: 4800},
			wantProfileStore: "2Gi",
			wantDeployType:   "compose",
			rtCompName:       "rt_controller_compose",
			dlCompName:       "dl_scheduler_compose",
			beCompName:       "be_telemetry_compose",
			bgCompName:       "bg_archiver_compose",
		},
	}

	for _, ps := range profileSpecs {
		t.Run(string(ps.profileType), func(t *testing.T) {
			profile := requireProfileByType(t, appDesc, ps.profileType)

			// Profile-level memory bandwidthAllocation and eligibilityRules
			require.NotNil(t, profile.DeviceConstraints)
			require.NotNil(t, profile.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, profile.DeviceConstraints.CapacityRequirements.Memory)
			assert.Equal(t, "2048Mi", profile.DeviceConstraints.CapacityRequirements.Memory.Size)
			require.NotNil(t, profile.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			assert.Equal(t, ps.wantProfileBW, *profile.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			require.NotNil(t, profile.DeviceConstraints.CapacityRequirements.Storage)
			assert.Equal(t, ps.wantProfileStore, *profile.DeviceConstraints.CapacityRequirements.Storage)
			require.NotNil(t, profile.DeviceConstraints.EligibilityRules)
			require.Len(t, *profile.DeviceConstraints.EligibilityRules, 1)
			require.NotNil(t, (*profile.DeviceConstraints.EligibilityRules)[0].PropertySelector)
			require.Len(t, (*profile.DeviceConstraints.EligibilityRules)[0].PropertySelector.MatchExpressions, 2)
			assert.Equal(t, "/supportedDeploymentTypes", (*profile.DeviceConstraints.EligibilityRules)[0].PropertySelector.MatchExpressions[0].Key)
			assert.Equal(t, []any{ps.wantDeployType}, *(*profile.DeviceConstraints.EligibilityRules)[0].PropertySelector.MatchExpressions[0].Values)

			// 1. real-time workload + performance/isolated CPU + L3 exclusive cache + percent bandwidth + property & label selectors
			rtComp := requireComponentByName(t, profile, ps.rtCompName)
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
			require.NotNil(t, rtCPU.Architectures)
			assert.Equal(t, []margoNonStdAPI.DeploymentCpuRequirementArchitectures{margoNonStdAPI.Amd64}, *rtCPU.Architectures)

			require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Cache)
			require.Len(t, *rtComp.DeviceConstraints.CapacityRequirements.Cache, 1)
			assert.Equal(t, margoNonStdAPI.DeploymentCacheRequirement{
				Level:      margoNonStdAPI.L3,
				Allocation: margoNonStdAPI.DeploymentCacheRequirementAllocationExclusive,
				Size:       "4096Ki",
			}, (*rtComp.DeviceConstraints.CapacityRequirements.Cache)[0])

			require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Memory)
			assert.Equal(t, "512Mi", rtComp.DeviceConstraints.CapacityRequirements.Memory.Size)
			require.NotNil(t, rtComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)
			assert.Equal(t, margoNonStdAPI.MemoryBandwidthAllocation{
				Unit:  margoNonStdAPI.Percent,
				Value: 35,
			}, *rtComp.DeviceConstraints.CapacityRequirements.Memory.BandwidthAllocation)

			require.NotNil(t, rtComp.DeviceConstraints.EligibilityRules)
			require.Len(t, *rtComp.DeviceConstraints.EligibilityRules, 1)
			rtRule := (*rtComp.DeviceConstraints.EligibilityRules)[0]
			require.NotNil(t, rtRule.PropertySelector)
			require.Len(t, rtRule.PropertySelector.MatchExpressions, 2)
			assert.Equal(t, "/workload/schedulingTypes", rtRule.PropertySelector.MatchExpressions[1].Key)
			assert.Equal(t, []any{"real-time"}, *rtRule.PropertySelector.MatchExpressions[1].Values)
			require.NotNil(t, rtRule.LabelSelector)
			require.Len(t, rtRule.LabelSelector.MatchExpressions, 1)
			assert.Equal(t, "rt-tier", rtRule.LabelSelector.MatchExpressions[0].Key)
			assert.Equal(t, []any{"critical"}, *rtRule.LabelSelector.MatchExpressions[0].Values)

			// 2. deadline workload + performance/isolated CPU + L3 shared cache + MBps bandwidth + eligibilityRules
			dlComp := requireComponentByName(t, profile, ps.dlCompName)
			require.NotNil(t, dlComp.Workload)
			require.NotNil(t, dlComp.Workload.Scheduling)
			assert.Equal(t, margoNonStdAPI.Deadline, *dlComp.Workload.Scheduling)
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
			dlCPU := (*dlComp.DeviceConstraints.CapacityRequirements.Cpu)[0]
			require.NotNil(t, dlCPU.Architectures)
			assert.Equal(t, []margoNonStdAPI.DeploymentCpuRequirementArchitectures{
				margoNonStdAPI.Amd64,
				margoNonStdAPI.Arm64,
			}, *dlCPU.Architectures)
			require.NotNil(t, dlComp.DeviceConstraints.CapacityRequirements.Cache)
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

			// 3. best-effort workload (nice) + efficiency/shared CPU + percent bandwidth + property & label selectors
			beComp := requireComponentByName(t, profile, ps.beCompName)
			require.NotNil(t, beComp.Workload)
			require.NotNil(t, beComp.Workload.Scheduling)
			assert.Equal(t, margoNonStdAPI.BestEffort, *beComp.Workload.Scheduling)
			require.NotNil(t, beComp.Workload.Nice)
			assert.Equal(t, 5, *beComp.Workload.Nice)
			assert.Nil(t, beComp.Workload.Priority)
			assert.Nil(t, beComp.Workload.Deadline)

			require.NotNil(t, beComp.DeviceConstraints)
			require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, beComp.DeviceConstraints.CapacityRequirements.Cpu)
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
			beRule := (*beComp.DeviceConstraints.EligibilityRules)[0]
			require.NotNil(t, beRule.PropertySelector)
			require.NotNil(t, beRule.LabelSelector)
			assert.Equal(t, "zone", beRule.LabelSelector.MatchExpressions[0].Key)
			assert.Equal(t, []any{"edge-cell-a"}, *beRule.LabelSelector.MatchExpressions[0].Values)

			// 4. background workload (nice) + low-power/shared CPU + MBps bandwidth + eligibilityRules
			bgComp := requireComponentByName(t, profile, ps.bgCompName)
			require.NotNil(t, bgComp.Workload)
			require.NotNil(t, bgComp.Workload.Scheduling)
			assert.Equal(t, margoNonStdAPI.Background, *bgComp.Workload.Scheduling)
			require.NotNil(t, bgComp.Workload.Nice)
			assert.Equal(t, 19, *bgComp.Workload.Nice)
			assert.Nil(t, bgComp.Workload.Priority)
			assert.Nil(t, bgComp.Workload.Deadline)

			require.NotNil(t, bgComp.DeviceConstraints)
			require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements)
			require.NotNil(t, bgComp.DeviceConstraints.CapacityRequirements.Cpu)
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
			bgRule := (*bgComp.DeviceConstraints.EligibilityRules)[0]
			require.NotNil(t, bgRule.PropertySelector)
			assert.Equal(t, "/workload/schedulingTypes", bgRule.PropertySelector.MatchExpressions[0].Key)
			assert.Equal(t, []any{"background"}, *bgRule.PropertySelector.MatchExpressions[0].Values)
		})
	}

	// Verify Symphony transformation handles all 8 components across Helm and Compose profiles
	transformer := NewMargoTransformer()
	catalog, solution, solutionContainer, err := transformer.AppPackageToSymphonyObjects(
		context.Background(),
		AppPackageDatabaseRow{
			PackageRequest: appPkg.Package,
			AppDescription: appDesc,
		},
		appPkg.Resources,
	)
	require.NoError(t, err)
	assert.Equal(t, "rt-full-spec-suite-v-1.0.0", catalog.ObjectMeta.Name)
	assert.Equal(t, "rt-full-spec-suite-v-1.0.0", solution.ObjectMeta.Name)
	assert.Equal(t, "rt-full-spec-suite-v-1.0.0", solutionContainer.ObjectMeta.Name)
	assert.Equal(t, "2", solution.Spec.Metadata["profileCount"])
	require.Len(t, solution.Spec.Components, 8)

	rtHelmSolComp := requireSolutionComponentByName(t, solution.Spec.Components, "rt-controller")
	assert.Equal(t, "helm.v3", rtHelmSolComp.Type)
	rtComposeSolComp := requireSolutionComponentByName(t, solution.Spec.Components, "rt_controller_compose")
	assert.Equal(t, "compose", rtComposeSolComp.Type)
	beHelmSolComp := requireSolutionComponentByName(t, solution.Spec.Components, "be-telemetry")
	assert.Equal(t, "helm.v3", beHelmSolComp.Type)
	bgComposeSolComp := requireSolutionComponentByName(t, solution.Spec.Components, "bg_archiver_compose")
	assert.Equal(t, "compose", bgComposeSolComp.Type)
}
