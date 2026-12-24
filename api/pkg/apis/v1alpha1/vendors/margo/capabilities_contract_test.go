package margo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eclipse-symphony/symphony/api/internal/margotest"
	"github.com/ghodss/yaml"
	nbiModels "github.com/margo/sandbox/non-standard/generatedCode/wfm/nbi"
	p "github.com/margo/sandbox/shared-lib/pointers"
	clModels "github.com/margo/sandbox/standard/generatedCode/wfm/sbi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type contractTestCPU = struct {
	Architecture *clModels.DeviceCapabilitiesManifestPropertiesCpusArchitecture `json:"architecture,omitempty"`
	Class        *clModels.DeviceCapabilitiesManifestPropertiesCpusClass        `json:"class,omitempty"`
	Cores        float32                                                        `json:"cores"`
	Frequency    *struct {
		BaseMHz *float32 `json:"baseMHz,omitempty"`
		MaxMHz  *float32 `json:"maxMHz,omitempty"`
	} `json:"frequency,omitempty"`
	Type *clModels.DeviceCapabilitiesManifestPropertiesCpusType `json:"type,omitempty"`
}

type contractTestCache = struct {
	AllocationTypes []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes `json:"allocationTypes"`
	Level           clModels.DeviceCapabilitiesManifestPropertiesCacheLevel             `json:"level"`
	Size            string                                                              `json:"size"`
}

func buildContractTestDevice(
	id, vendor, modelNumber, serialNumber string,
) *clModels.DeviceCapabilitiesManifest {
	d := &clModels.DeviceCapabilitiesManifest{}
	d.Properties.Id = id
	d.Properties.Vendor = vendor
	d.Properties.ModelNumber = modelNumber
	d.Properties.SerialNumber = serialNumber
	return d
}

func withContractCPU(
	device *clModels.DeviceCapabilitiesManifest,
	arch clModels.DeviceCapabilitiesManifestPropertiesCpusArchitecture,
	cpuClass clModels.DeviceCapabilitiesManifestPropertiesCpusClass,
	cpuType clModels.DeviceCapabilitiesManifestPropertiesCpusType,
	cores float32,
	baseMHz float32,
	maxMHz float32,
) *clModels.DeviceCapabilitiesManifest {
	cpu := contractTestCPU{
		Architecture: &arch,
		Class:        &cpuClass,
		Type:         &cpuType,
		Cores:        cores,
		Frequency: &struct {
			BaseMHz *float32 `json:"baseMHz,omitempty"`
			MaxMHz  *float32 `json:"maxMHz,omitempty"`
		}{
			BaseMHz: &baseMHz,
			MaxMHz:  &maxMHz,
		},
	}
	if device.Properties.Cpus == nil {
		device.Properties.Cpus = &[]contractTestCPU{}
	}
	*device.Properties.Cpus = append(*device.Properties.Cpus, cpu)
	return device
}

func withContractCache(
	device *clModels.DeviceCapabilitiesManifest,
	level clModels.DeviceCapabilitiesManifestPropertiesCacheLevel,
	allocations []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes,
	size string,
) *clModels.DeviceCapabilitiesManifest {
	cacheItem := contractTestCache{
		Level:           level,
		AllocationTypes: allocations,
		Size:            size,
	}
	if device.Properties.Cache == nil {
		device.Properties.Cache = &[]contractTestCache{}
	}
	*device.Properties.Cache = append(*device.Properties.Cache, cacheItem)
	return device
}

func withContractMemory(
	device *clModels.DeviceCapabilitiesManifest,
	size string,
	bandwidthAllocationTypes []clModels.DeviceCapabilitiesManifestPropertiesMemoryBandwidthAllocationTypes,
) *clModels.DeviceCapabilitiesManifest {
	device.Properties.Memory = &struct {
		BandwidthAllocationTypes *[]clModels.DeviceCapabilitiesManifestPropertiesMemoryBandwidthAllocationTypes `json:"bandwidthAllocationTypes,omitempty"`
		Size                     string                                                                         `json:"size"`
	}{
		Size:                     size,
		BandwidthAllocationTypes: &bandwidthAllocationTypes,
	}
	return device
}

func withContractWorkload(
	device *clModels.DeviceCapabilitiesManifest,
	schedulingTypes []clModels.WorkloadSchedulingType,
) *clModels.DeviceCapabilitiesManifest {
	copied := append([]clModels.WorkloadSchedulingType(nil), schedulingTypes...)
	device.Properties.Workload = &struct {
		SchedulingTypes *[]clModels.WorkloadSchedulingType `json:"schedulingTypes,omitempty"`
	}{
		SchedulingTypes: &copied,
	}
	return device
}

func withContractLabels(
	device *clModels.DeviceCapabilitiesManifest,
	labels map[string]interface{},
) *clModels.DeviceCapabilitiesManifest {
	result := make(
		map[string]clModels.DeviceCapabilitiesManifest_Labels_AdditionalProperties,
		len(labels),
	)
	for k, v := range labels {
		raw, err := json.Marshal(v)
		if err != nil {
			panic("withContractLabels: failed to marshal label value: " + err.Error())
		}
		var prop clModels.DeviceCapabilitiesManifest_Labels_AdditionalProperties
		if err := json.Unmarshal(raw, &prop); err != nil {
			panic("withContractLabels: failed to unmarshal label value: " + err.Error())
		}
		result[k] = prop
	}
	device.Labels = &result
	return device
}

func TestCapabilitiesContract_RTSerialization(t *testing.T) {
	device := buildContractTestDevice("test-device-rt-01", "Acme Industrial", "RT-Edge-9000", "SN-88234-A")

	withContractCPU(
		device,
		clModels.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
		clModels.DeviceCapabilitiesManifestPropertiesCpusClassPerformance,
		clModels.DeviceCapabilitiesManifestPropertiesCpusTypeIsolated,
		4.0,
		2400.0,
		4800.0,
	)

	withContractCache(
		device,
		clModels.DeviceCapabilitiesManifestPropertiesCacheLevelL3,
		[]clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
			clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
		},
		"9216Ki",
	)

	withContractMemory(
		device,
		"1024Mi",
		[]clModels.DeviceCapabilitiesManifestPropertiesMemoryBandwidthAllocationTypes{
			clModels.PercentThrottling,
			clModels.RateLimiting,
		},
	)

	withContractLabels(
		device,
		map[string]interface{}{
			"env":        "production",
			"tier":       float32(1.0),
			"realtime":   true,
			"tags":       []string{"rt", "low-latency"},
			"priorities": []float32{1.0, 2.0},
		},
	)

	device.Properties.Storage = p.Ptr("64Gi")
	device.Properties.SupportedDeploymentTypes = &[]clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes{
		clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm,
		clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesCompose,
	}
	device.Properties.SupportedRuntimes = &[]clModels.DeviceCapabilitiesManifestPropertiesSupportedRuntimes{
		clModels.DeviceCapabilitiesManifestPropertiesSupportedRuntimesOci,
	}

	payload, err := json.Marshal(device)
	require.NoError(t, err, "failed to marshal Sandbox client DeviceCapabilitiesManifest")
	require.NotEmpty(t, payload)

	// Exercise the production ConvertAtoB bridge used by DeviceMgmtVendor
	var rawCapabilities any
	require.NoError(t, json.Unmarshal(payload, &rawCapabilities))
	symphonyDevice, err := ConvertAtoB[any, clModels.DeviceCapabilitiesManifest](rawCapabilities)
	require.NoError(t, err, "ConvertAtoB into DeviceCapabilitiesManifest must succeed")
	require.NotNil(t, symphonyDevice)

	assert.Equal(t, "test-device-rt-01", symphonyDevice.Properties.Id)
	assert.Equal(t, "Acme Industrial", symphonyDevice.Properties.Vendor)
	assert.Equal(t, "RT-Edge-9000", symphonyDevice.Properties.ModelNumber)
	assert.Equal(t, "SN-88234-A", symphonyDevice.Properties.SerialNumber)

	require.NotNil(t, symphonyDevice.Properties.Cpus)
	require.Len(t, *symphonyDevice.Properties.Cpus, 1)
	cpu := (*symphonyDevice.Properties.Cpus)[0]
	require.NotNil(t, cpu.Architecture)
	assert.Equal(t, clModels.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64, *cpu.Architecture)
	require.NotNil(t, cpu.Class)
	assert.Equal(t, clModels.DeviceCapabilitiesManifestPropertiesCpusClassPerformance, *cpu.Class)
	require.NotNil(t, cpu.Type)
	assert.Equal(t, clModels.DeviceCapabilitiesManifestPropertiesCpusTypeIsolated, *cpu.Type)
	assert.Equal(t, float32(4.0), cpu.Cores)
	require.NotNil(t, cpu.Frequency)
	require.NotNil(t, cpu.Frequency.BaseMHz)
	assert.Equal(t, float32(2400.0), *cpu.Frequency.BaseMHz)
	require.NotNil(t, cpu.Frequency.MaxMHz)
	assert.Equal(t, float32(4800.0), *cpu.Frequency.MaxMHz)

	require.NotNil(t, symphonyDevice.Properties.Cache)
	require.Len(t, *symphonyDevice.Properties.Cache, 1)
	cacheEntry := (*symphonyDevice.Properties.Cache)[0]
	assert.Equal(t, clModels.DeviceCapabilitiesManifestPropertiesCacheLevelL3, cacheEntry.Level)
	assert.Equal(t, "9216Ki", cacheEntry.Size)
	assert.ElementsMatch(t, []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
		clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
		clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
	}, cacheEntry.AllocationTypes)

	require.NotNil(t, symphonyDevice.Properties.Memory)
	assert.Equal(t, "1024Mi", symphonyDevice.Properties.Memory.Size)
	require.NotNil(t, symphonyDevice.Properties.Memory.BandwidthAllocationTypes)
	assert.ElementsMatch(t, []clModels.DeviceCapabilitiesManifestPropertiesMemoryBandwidthAllocationTypes{
		clModels.PercentThrottling,
		clModels.RateLimiting,
	}, *symphonyDevice.Properties.Memory.BandwidthAllocationTypes)

	require.NotNil(t, symphonyDevice.Properties.Storage)
	assert.Equal(t, "64Gi", *symphonyDevice.Properties.Storage)

	require.NotNil(t, symphonyDevice.Properties.SupportedDeploymentTypes)
	assert.ElementsMatch(t, []clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes{
		clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm,
		clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesCompose,
	}, *symphonyDevice.Properties.SupportedDeploymentTypes)

	require.NotNil(t, symphonyDevice.Properties.SupportedRuntimes)
	assert.ElementsMatch(t, []clModels.DeviceCapabilitiesManifestPropertiesSupportedRuntimes{
		clModels.DeviceCapabilitiesManifestPropertiesSupportedRuntimesOci,
	}, *symphonyDevice.Properties.SupportedRuntimes)

	require.NotNil(t, symphonyDevice.Labels)
	assert.Contains(t, *symphonyDevice.Labels, "env")
	assert.Contains(t, *symphonyDevice.Labels, "realtime")
	assert.Contains(t, *symphonyDevice.Labels, "tags")

	roundTripPayload, err := json.Marshal(symphonyDevice)
	require.NoError(t, err)
	assert.JSONEq(t, string(payload), string(roundTripPayload), "bidirectional JSON serialization must match exactly")

	// Also verify cross-schema conversion between nbi.DeviceConstraints and sbi.DeviceConstraints
	nbiClass := nbiModels.DeploymentCpuRequirementClass("performance")
	nbiType := nbiModels.DeploymentCpuRequirementType("isolated")
	nbiConstraints := nbiModels.DeviceConstraints{
		CapacityRequirements: &nbiModels.CapacityRequirements{
			Cpu: &[]nbiModels.DeploymentCpuRequirement{
				{
					Name:  p.Ptr("caterpillar"),
					Cores: 1.0,
					Class: &nbiClass,
					Type:  &nbiType,
				},
			},
			Cache: &[]nbiModels.DeploymentCacheRequirement{
				{
					Level:      nbiModels.DeploymentCacheRequirementLevel("L3"),
					Allocation: nbiModels.DeploymentCacheRequirementAllocation("exclusive"),
					Size:       "9216Ki",
				},
			},
			Memory: &nbiModels.DeploymentMemoryRequirement{
				Size: "1024Mi",
			},
			Storage: p.Ptr("2Gi"),
		},
	}

	sbiConstraints, err := ConvertAtoB[nbiModels.DeviceConstraints, clModels.DeviceConstraints](nbiConstraints)
	require.NoError(t, err, "ConvertAtoB[nbi.DeviceConstraints, sbi.DeviceConstraints] must succeed")
	require.NotNil(t, sbiConstraints)
	require.NotNil(t, sbiConstraints.CapacityRequirements)
	require.NotNil(t, sbiConstraints.CapacityRequirements.Cpu)
	require.Len(t, *sbiConstraints.CapacityRequirements.Cpu, 1)
	assert.Equal(t, clModels.DeploymentCpuRequirementTypeIsolated, *(*sbiConstraints.CapacityRequirements.Cpu)[0].Type)
	require.NotNil(t, sbiConstraints.CapacityRequirements.Cache)
	require.Len(t, *sbiConstraints.CapacityRequirements.Cache, 1)
	assert.Equal(t, clModels.DeploymentCacheRequirementLevelL3, (*sbiConstraints.CapacityRequirements.Cache)[0].Level)
	assert.Equal(t, clModels.DeploymentCacheRequirementAllocationExclusive, (*sbiConstraints.CapacityRequirements.Cache)[0].Allocation)
}

func TestCapabilitiesContract_CanonicalJSONFixture(t *testing.T) {
	canonicalBytes, err := os.ReadFile(margotest.VendorsTestdataPath(t, "canonical-device-capabilities.json"))
	require.NoError(t, err, "reading testdata/canonical-device-capabilities.json must succeed")

	var manifest clModels.DeviceCapabilitiesManifest
	dec := json.NewDecoder(bytes.NewReader(canonicalBytes))
	dec.DisallowUnknownFields()
	err = dec.Decode(&manifest)
	require.NoError(t, err, "unmarshaling canonical JSON fixture with DisallowUnknownFields must succeed")

	assert.Equal(t, "canon-rt-dev-01", manifest.Properties.Id)
	assert.Equal(t, "Margo Spec Vendor", manifest.Properties.Vendor)
	assert.Equal(t, "M-2026", manifest.Properties.ModelNumber)
	assert.Equal(t, "SN-001-A", manifest.Properties.SerialNumber)
	require.NotNil(t, manifest.Properties.Storage)
	assert.Equal(t, "128Gi", *manifest.Properties.Storage)

	require.NotNil(t, manifest.Properties.Cpus)
	require.Len(t, *manifest.Properties.Cpus, 1)
	cpu := (*manifest.Properties.Cpus)[0]
	assert.Equal(t, clModels.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64, *cpu.Architecture)
	assert.Equal(t, clModels.DeviceCapabilitiesManifestPropertiesCpusClassPerformance, *cpu.Class)
	assert.Equal(t, clModels.DeviceCapabilitiesManifestPropertiesCpusTypeIsolated, *cpu.Type)
	assert.Equal(t, float32(4.0), cpu.Cores)
	require.NotNil(t, cpu.Frequency)
	assert.Equal(t, float32(2600.0), *cpu.Frequency.BaseMHz)
	assert.Equal(t, float32(4900.0), *cpu.Frequency.MaxMHz)

	require.NotNil(t, manifest.Properties.Cache)
	require.Len(t, *manifest.Properties.Cache, 1)
	cache := (*manifest.Properties.Cache)[0]
	assert.Equal(t, clModels.DeviceCapabilitiesManifestPropertiesCacheLevelL3, cache.Level)
	assert.Equal(t, "9216Ki", cache.Size)
	assert.ElementsMatch(t, []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
		clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
		clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
	}, cache.AllocationTypes)

	require.NotNil(t, manifest.Properties.Memory)
	assert.Equal(t, "1024Mi", manifest.Properties.Memory.Size)
	assert.ElementsMatch(t, []clModels.DeviceCapabilitiesManifestPropertiesMemoryBandwidthAllocationTypes{
		clModels.PercentThrottling,
		clModels.RateLimiting,
	}, *manifest.Properties.Memory.BandwidthAllocationTypes)

	require.NotNil(t, manifest.Properties.SupportedDeploymentTypes)
	assert.ElementsMatch(t, []clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypes{
		clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesHelm,
		clModels.DeviceCapabilitiesManifestPropertiesSupportedDeploymentTypesCompose,
	}, *manifest.Properties.SupportedDeploymentTypes)

	require.NotNil(t, manifest.Properties.SupportedRuntimes)
	assert.ElementsMatch(t, []clModels.DeviceCapabilitiesManifestPropertiesSupportedRuntimes{
		clModels.DeviceCapabilitiesManifestPropertiesSupportedRuntimesOci,
	}, *manifest.Properties.SupportedRuntimes)

	require.NotNil(t, manifest.Labels)
	assert.Contains(t, *manifest.Labels, "zone")
}

type openAPIDocument struct {
	Paths      map[string]map[string]any `json:"paths"`
	Components openAPIComponents         `json:"components"`
}

type openAPIComponents struct {
	Schemas map[string]*openAPISchema `json:"schemas"`
}

type openAPIType struct {
	Single string
	Multi  []string
}

func (t *openAPIType) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		t.Single = single
		return nil
	}
	var multi []string
	if err := json.Unmarshal(data, &multi); err != nil {
		return err
	}
	t.Multi = multi
	return nil
}

func (t openAPIType) primary() string {
	if t.Single != "" {
		return t.Single
	}
	for _, v := range t.Multi {
		if v != "null" {
			return v
		}
	}
	return ""
}

type openAPISchema struct {
	Ref                  string                       `json:"$ref"`
	Type                 openAPIType                  `json:"type"`
	Required             []string                     `json:"required"`
	Properties           map[string]*openAPISchema    `json:"properties"`
	Items                *openAPISchema               `json:"items"`
	Enum                 []any                        `json:"enum"`
	OneOf                []*openAPISchema             `json:"oneOf"`
	AdditionalProperties *openAPIAdditionalProperties `json:"additionalProperties"`
	XGoType              string                       `json:"x-go-type"`
}

type openAPIAdditionalProperties struct {
	Allowed *bool
	Schema  *openAPISchema
}

func (a *openAPIAdditionalProperties) UnmarshalJSON(data []byte) error {
	var allowed bool
	if err := json.Unmarshal(data, &allowed); err == nil {
		a.Allowed = &allowed
		return nil
	}
	var schema openAPISchema
	if err := json.Unmarshal(data, &schema); err != nil {
		return err
	}
	a.Schema = &schema
	return nil
}

func decodeOpenAPIDocument(t *testing.T, path string, rawYAML []byte) *openAPIDocument {
	t.Helper()
	var doc openAPIDocument
	require.NoError(t, yaml.Unmarshal(rawYAML, &doc), "must decode OpenAPI document %s", path)
	require.NotEmpty(t, doc.Components.Schemas, "OpenAPI document %s must contain components.schemas", path)
	return &doc
}

func requireOpenAPISchema(t *testing.T, docLabel string, schemas map[string]*openAPISchema, schemaName string) *openAPISchema {
	t.Helper()
	schema, ok := schemas[schemaName]
	require.True(t, ok && schema != nil, "%s OpenAPI spec must contain schema %s", docLabel, schemaName)
	return schema
}

func TestCapabilitiesContract_OpenAPISpecsAlignment(t *testing.T) {
	nbiSpecPath := margotest.RequireSiblingPath(t, "sandbox", "non-standard", "spec", "wfm-nbi.yaml")
	sbiSnapshotPath := margotest.RequireSiblingPath(t, "sandbox", "standard", "snapshot.spec.yaml")
	sbiUpstreamSpecPath := margotest.RequireSiblingPath(
		t,
		"specification", "system-design", "specification", "margo-management-interface", "workload-management-api-1.0.0-rc.3.yaml",
	)

	nbiBytes, err := os.ReadFile(nbiSpecPath)
	require.NoError(t, err, "must read sandbox/non-standard/spec/wfm-nbi.yaml")

	sbiSnapshotBytes, err := os.ReadFile(sbiSnapshotPath)
	require.NoError(t, err, "must read sandbox/standard/snapshot.spec.yaml")

	upstreamBytes, err := os.ReadFile(sbiUpstreamSpecPath)
	require.NoError(t, err, "must read upstream SBI spec %s", sbiUpstreamSpecPath)

	var rawSBIDoc, rawUpstreamDoc map[string]any
	require.NoError(t, yaml.Unmarshal(sbiSnapshotBytes, &rawSBIDoc))
	require.NoError(t, yaml.Unmarshal(upstreamBytes, &rawUpstreamDoc))
	assert.Equal(t, rawUpstreamDoc, rawSBIDoc,
		"sandbox/standard/snapshot.spec.yaml parsed OpenAPI structure must match workload-management-api-1.0.0-rc.3.yaml")

	nbiDoc := decodeOpenAPIDocument(t, nbiSpecPath, nbiBytes)
	sbiDoc := decodeOpenAPIDocument(t, sbiSnapshotPath, sbiSnapshotBytes)

	// Validate RT capability, constraint, and workload schema structure in both SBI and NBI specs
	assertOpenAPISchemaPropertiesAndEnums(t, sbiDoc, nbiDoc)

	// Strictly validate all testdata JSON & YAML fixtures against the OpenAPI 3.0 schemas in SBI and NBI specs
	validateFixtureAgainstOpenAPISchema(t, sbiDoc, "DeviceCapabilitiesManifest",
		margotest.VendorsTestdataPath(t, "canonical-device-capabilities.json"))
	validateFixtureAgainstOpenAPISchema(t, sbiDoc, "DeviceCapabilitiesManifest",
		margotest.ManagersTestdataPath(t, "k3s-device-capabilities.json"))
	validateFixtureAgainstOpenAPISchema(t, sbiDoc, "DeviceCapabilitiesManifest",
		margotest.ManagersTestdataPath(t, "compose-device-capabilities.json"))

	pkgFiles, err := filepath.Glob(margotest.ManagersTestdataPath(t, "*.yaml"))
	require.NoError(t, err)
	require.NotEmpty(t, pkgFiles, "managers testdata must contain at least one margo.yaml fixture")
	for _, pkgPath := range pkgFiles {
		validateMargoYAMLRTSubschemas(t, nbiDoc, pkgPath)
	}

	// Verify SBI /api/v1/capabilities/{deviceId} PUT endpoint and RT capability schemas exist in spec
	capPath, ok := sbiDoc.Paths["/api/v1/capabilities/{deviceId}"]
	require.True(t, ok, "SBI spec must define /api/v1/capabilities/{deviceId}")
	assert.Contains(t, capPath, "put", "SBI spec must define PUT on /api/v1/capabilities/{deviceId}")

	for _, schemaName := range []string{
		"DeviceCapabilitiesManifest",
		"DeviceConstraints",
		"CapacityRequirements",
		"DeploymentCpuRequirement",
		"DeploymentCacheRequirement",
		"DeploymentMemoryRequirement",
		"MemoryBandwidthAllocation",
		"Workload",
	} {
		requireOpenAPISchema(t, "SBI", sbiDoc.Components.Schemas, schemaName)
	}

	// Verify NBI OpenAPI spec contains matching RT deployment constraint schemas
	for _, schemaName := range []string{
		"ApplicationDeploymentManifestRequest",
		"DeviceConstraints",
		"CapacityRequirements",
		"DeploymentCpuRequirement",
		"DeploymentCacheRequirement",
		"DeploymentMemoryRequirement",
		"MemoryBandwidthAllocation",
		"Workload",
	} {
		requireOpenAPISchema(t, "NBI", nbiDoc.Components.Schemas, schemaName)
	}
}

func assertOpenAPISchemaPropertiesAndEnums(t *testing.T, sbiDoc, nbiDoc *openAPIDocument) {
	t.Helper()

	sbiSchemas := sbiDoc.Components.Schemas
	nbiSchemas := nbiDoc.Components.Schemas

	// Shared RT schemas that must stay structurally aligned between SBI and NBI
	sharedSpecs := []struct {
		schemaName      string
		requiredKeys    []string
		nbiRequiredKeys []string
		propTypes       map[string]string
		propRefs        map[string]string
		propEnums       map[string][]any
	}{
		{
			schemaName:   "DeploymentCpuRequirement",
			requiredKeys: []string{"cores"},
			propTypes: map[string]string{
				"cores":         "number",
				"architectures": "array",
				"class":         "string",
				"type":          "string",
				"name":          "string",
			},
			propEnums: map[string][]any{
				"class": {"performance", "efficiency", "low-power"},
				"type":  {"isolated", "shared"},
			},
		},
		{
			schemaName:      "DeploymentCacheRequirement",
			requiredKeys:    []string{"level", "allocation"},
			nbiRequiredKeys: []string{"level", "allocation", "size"},
			propTypes: map[string]string{
				"level":      "string",
				"allocation": "string",
				"size":       "string",
			},
			propEnums: map[string][]any{
				"level":      {"L3", "L2", "L1d", "L1i"},
				"allocation": {"exclusive", "shared"},
			},
		},
		{
			schemaName:   "DeploymentMemoryRequirement",
			requiredKeys: []string{"size"},
			propTypes: map[string]string{
				"size": "string",
			},
			propRefs: map[string]string{
				"bandwidthAllocation": "#/components/schemas/MemoryBandwidthAllocation",
			},
		},
		{
			schemaName:   "MemoryBandwidthAllocation",
			requiredKeys: []string{"unit", "value"},
			propTypes: map[string]string{
				"unit":  "string",
				"value": "integer",
			},
			propEnums: map[string][]any{
				"unit": {"percent", "MBps"},
			},
		},
		{
			schemaName: "Workload",
			propTypes: map[string]string{
				"priority": "integer",
				"nice":     "integer",
			},
		},
		{
			schemaName: "WorkloadDeadline",
			propTypes: map[string]string{
				"deadline": "integer",
				"period":   "integer",
				"runtime":  "integer",
			},
		},
	}

	for _, spec := range sharedSpecs {
		for docLabel, schemas := range map[string]map[string]*openAPISchema{"SBI": sbiSchemas, "NBI": nbiSchemas} {
			schemaObj := requireOpenAPISchema(t, docLabel, schemas, spec.schemaName)

			expectedReqKeys := spec.requiredKeys
			if docLabel == "NBI" && len(spec.nbiRequiredKeys) > 0 {
				expectedReqKeys = spec.nbiRequiredKeys
			}
			if len(expectedReqKeys) > 0 {
				require.NotEmpty(t, schemaObj.Required, "%s.%s must declare required fields", docLabel, spec.schemaName)
				assert.ElementsMatch(t, expectedReqKeys, schemaObj.Required, "%s.%s required fields mismatch", docLabel, spec.schemaName)
			}

			require.NotEmpty(t, schemaObj.Properties, "%s.%s must have properties", docLabel, spec.schemaName)
			for propName, wantType := range spec.propTypes {
				propSchema, ok := schemaObj.Properties[propName]
				require.True(t, ok && propSchema != nil, "%s.%s must have property %s", docLabel, spec.schemaName, propName)
				assert.Equal(t, wantType, propSchema.Type.primary(), "%s.%s.%s type mismatch", docLabel, spec.schemaName, propName)
			}
			for propName, wantRef := range spec.propRefs {
				propSchema, ok := schemaObj.Properties[propName]
				require.True(t, ok && propSchema != nil, "%s.%s must have property %s", docLabel, spec.schemaName, propName)
				assert.Equal(t, wantRef, propSchema.Ref, "%s.%s.%s $ref mismatch", docLabel, spec.schemaName, propName)
			}
			for propName, wantEnums := range spec.propEnums {
				propSchema, ok := schemaObj.Properties[propName]
				require.True(t, ok && propSchema != nil, "%s.%s must have property %s", docLabel, spec.schemaName, propName)
				assert.ElementsMatch(t, wantEnums, propSchema.Enum, "%s.%s.%s enum mismatch", docLabel, spec.schemaName, propName)
			}
		}
	}

	// Verify WorkloadSchedulingType enum in both SBI and NBI
	for docLabel, schemas := range map[string]map[string]*openAPISchema{"SBI": sbiSchemas, "NBI": nbiSchemas} {
		schedType := requireOpenAPISchema(t, docLabel, schemas, "WorkloadSchedulingType")
		assert.ElementsMatch(t,
			[]any{"background", "best-effort", "deadline", "real-time"},
			schedType.Enum,
			"%s WorkloadSchedulingType enum mismatch", docLabel,
		)
	}
}

func validateFixtureAgainstOpenAPISchema(t *testing.T, doc *openAPIDocument, schemaName string, fixturePath string) {
	t.Helper()
	rawBytes, err := os.ReadFile(fixturePath)
	require.NoError(t, err, "must read fixture %s", fixturePath)

	var jsonBytes []byte
	if strings.HasSuffix(fixturePath, ".yaml") || strings.HasSuffix(fixturePath, ".yml") {
		jsonBytes, err = yaml.YAMLToJSON(rawBytes)
		require.NoError(t, err, "must convert YAML fixture %s to JSON", fixturePath)
	} else {
		jsonBytes = rawBytes
	}

	var value any
	require.NoError(t, json.Unmarshal(jsonBytes, &value))

	rootSchema := requireOpenAPISchema(t, "OpenAPI", doc.Components.Schemas, schemaName)

	err = validateOpenAPIValue(doc, rootSchema, value, schemaName)
	require.NoError(t, err, "fixture %s failed OpenAPI schema %s validation", filepath.Base(fixturePath), schemaName)
}

func validateMargoYAMLRTSubschemas(t *testing.T, nbiDoc *openAPIDocument, fixturePath string) {
	t.Helper()
	rawBytes, err := os.ReadFile(fixturePath)
	require.NoError(t, err, "must read margo.yaml fixture %s", fixturePath)

	jsonBytes, err := yaml.YAMLToJSON(rawBytes)
	require.NoError(t, err, "must convert %s to JSON", fixturePath)

	// Verify strict Go struct unmarshaling against generated nbiModels.AppDescription
	var appDesc nbiModels.AppDescription
	require.NoError(t, json.Unmarshal(jsonBytes, &appDesc), "unmarshaling %s into nbi.AppDescription must succeed", filepath.Base(fixturePath))

	var root map[string]any
	require.NoError(t, json.Unmarshal(jsonBytes, &root))

	compSchema := requireOpenAPISchema(t, "NBI", nbiDoc.Components.Schemas, "ApplicationDeploymentProfileComponent")
	dcSchema := requireOpenAPISchema(t, "NBI", nbiDoc.Components.Schemas, "DeviceConstraints")
	paramMapSchema := requireOpenAPISchema(t, "NBI", nbiDoc.Components.Schemas, "AppDescriptionParametersMap")
	configSchema := requireOpenAPISchema(t, "NBI", nbiDoc.Components.Schemas, "AppConfigurationSchema")

	profiles, ok := root["deploymentProfiles"].([]any)
	require.True(t, ok && len(profiles) > 0, "%s must contain deploymentProfiles", filepath.Base(fixturePath))

	for pIdx, pRaw := range profiles {
		pMap, ok := pRaw.(map[string]any)
		require.True(t, ok)

		if dc, exists := pMap["deviceConstraints"]; exists {
			require.NoError(t, validateOpenAPIValue(nbiDoc, dcSchema, dc, fmt.Sprintf("%s.deploymentProfiles[%d].deviceConstraints", filepath.Base(fixturePath), pIdx)))
		}

		comps, ok := pMap["components"].([]any)
		require.True(t, ok && len(comps) > 0)
		for cIdx, cRaw := range comps {
			require.NoError(t, validateOpenAPIValue(nbiDoc, compSchema, cRaw, fmt.Sprintf("%s.deploymentProfiles[%d].components[%d]", filepath.Base(fixturePath), pIdx, cIdx)))
		}
	}

	if params, exists := root["parameters"]; exists {
		require.NoError(t, validateOpenAPIValue(nbiDoc, paramMapSchema, params, filepath.Base(fixturePath)+".parameters"))
	}
	if cfg, exists := root["configuration"]; exists {
		require.NoError(t, validateOpenAPIValue(nbiDoc, configSchema, cfg, filepath.Base(fixturePath)+".configuration"))
	}
}

func resolveOpenAPISchemaRef(doc *openAPIDocument, schema *openAPISchema) *openAPISchema {
	if schema == nil || schema.Ref == "" {
		return schema
	}
	const prefix = "#/components/schemas/"
	if strings.HasPrefix(schema.Ref, prefix) {
		name := strings.TrimPrefix(schema.Ref, prefix)
		if target, exists := doc.Components.Schemas[name]; exists && target != nil {
			return target
		}
	}
	return schema
}

func validateOpenAPIValue(doc *openAPIDocument, schema *openAPISchema, val any, path string) error {
	schema = resolveOpenAPISchemaRef(doc, schema)
	if schema == nil || val == nil {
		return nil
	}

	if len(schema.OneOf) > 0 {
		for _, candidate := range schema.OneOf {
			if candidate != nil && validateOpenAPIValue(doc, candidate, val, path) == nil {
				return nil
			}
		}
		return fmt.Errorf("%s: value %T did not match any oneOf branch", path, val)
	}

	if len(schema.Enum) > 0 {
		matched := false
		for _, ev := range schema.Enum {
			if fmt.Sprintf("%v", ev) == fmt.Sprintf("%v", val) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s: value %v not in enum %v", path, val, schema.Enum)
		}
	}

	// Skip strict object/map check when x-go-type is interface{} (e.g., parameter values)
	if schema.XGoType == "interface{}" {
		return nil
	}

	schemaType := schema.Type.primary()
	switch schemaType {
	case "object", "":
		objVal, ok := val.(map[string]any)
		if !ok {
			if schemaType == "object" {
				return fmt.Errorf("%s: expected object, got %T", path, val)
			}
			return nil
		}

		for _, reqField := range schema.Required {
			if strings.Contains(reqField, ".") {
				continue
			}
			if _, exists := objVal[reqField]; !exists {
				return fmt.Errorf("%s: missing required field %q", path, reqField)
			}
		}

		hasProps := len(schema.Properties) > 0
		for k, v := range objVal {
			if hasProps {
				if propSchema, exists := schema.Properties[k]; exists {
					if err := validateOpenAPIValue(doc, propSchema, v, path+"."+k); err != nil {
						return err
					}
					continue
				}
			}
			if strings.HasPrefix(k, "x-") && strings.HasSuffix(k, "-extensions") {
				continue
			}
			if schema.AdditionalProperties != nil {
				if schema.AdditionalProperties.Schema != nil {
					if err := validateOpenAPIValue(doc, schema.AdditionalProperties.Schema, v, path+"."+k); err != nil {
						return err
					}
					continue
				}
				if schema.AdditionalProperties.Allowed != nil && *schema.AdditionalProperties.Allowed {
					continue
				}
			}
			if hasProps {
				return fmt.Errorf("%s: unexpected property %q not defined in OpenAPI schema", path, k)
			}
		}

	case "array":
		arrVal, ok := val.([]any)
		if !ok {
			return fmt.Errorf("%s: expected array, got %T", path, val)
		}
		if schema.Items != nil {
			for idx, item := range arrVal {
				if err := validateOpenAPIValue(doc, schema.Items, item, fmt.Sprintf("%s[%d]", path, idx)); err != nil {
					return err
				}
			}
		}

	case "string":
		if _, ok := val.(string); !ok {
			return fmt.Errorf("%s: expected string, got %T (%v)", path, val, val)
		}

	case "number":
		if _, ok := val.(float64); !ok {
			return fmt.Errorf("%s: expected number, got %T (%v)", path, val, val)
		}

	case "integer":
		num, ok := val.(float64)
		if !ok || num != float64(int64(num)) {
			return fmt.Errorf("%s: expected integer, got %T (%v)", path, val, val)
		}

	case "boolean":
		if _, ok := val.(bool); !ok {
			return fmt.Errorf("%s: expected boolean, got %T (%v)", path, val, val)
		}
	}

	return nil
}

func TestCapabilitiesContract_CanonicalFixtureRoundTrip(t *testing.T) {
	canonicalBytes, err := os.ReadFile(margotest.VendorsTestdataPath(t, "canonical-device-capabilities.json"))
	require.NoError(t, err, "reading testdata/canonical-device-capabilities.json must succeed")

	var manifest clModels.DeviceCapabilitiesManifest
	dec := json.NewDecoder(bytes.NewReader(canonicalBytes))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&manifest), "decoding canonical JSON fixture must succeed")

	marshaled, err := json.Marshal(&manifest)
	require.NoError(t, err, "re-marshaling canonical DeviceCapabilitiesManifest must succeed")
	assert.JSONEq(t, string(canonicalBytes), string(marshaled), "canonical fixture JSON must round-trip losslessly")
}

func assertFullRTCapabilitiesManifest(t *testing.T, actual *clModels.DeviceCapabilitiesManifest, expectedID string) {
	t.Helper()
	require.NotNil(t, actual)
	assert.Equal(t, expectedID, actual.Properties.Id)

	// CPUs: all three classes (performance, efficiency, low-power), both types (isolated, shared), and frequencies (baseMHz, maxMHz)
	require.NotNil(t, actual.Properties.Cpus)
	require.Len(t, *actual.Properties.Cpus, 3)

	expectedCPUs := []struct {
		arch    clModels.DeviceCapabilitiesManifestPropertiesCpusArchitecture
		class   clModels.DeviceCapabilitiesManifestPropertiesCpusClass
		cpuType clModels.DeviceCapabilitiesManifestPropertiesCpusType
		cores   float32
		baseMHz float32
		maxMHz  float32
	}{
		{
			arch:    clModels.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
			class:   clModels.DeviceCapabilitiesManifestPropertiesCpusClassPerformance,
			cpuType: clModels.DeviceCapabilitiesManifestPropertiesCpusTypeIsolated,
			cores:   4.0,
			baseMHz: 2600.0,
			maxMHz:  5200.0,
		},
		{
			arch:    clModels.DeviceCapabilitiesManifestPropertiesCpusArchitectureAmd64,
			class:   clModels.DeviceCapabilitiesManifestPropertiesCpusClassEfficiency,
			cpuType: clModels.DeviceCapabilitiesManifestPropertiesCpusTypeShared,
			cores:   8.0,
			baseMHz: 1800.0,
			maxMHz:  3900.0,
		},
		{
			arch:    clModels.DeviceCapabilitiesManifestPropertiesCpusArchitectureArm64,
			class:   clModels.DeviceCapabilitiesManifestPropertiesCpusClassLowPower,
			cpuType: clModels.DeviceCapabilitiesManifestPropertiesCpusTypeShared,
			cores:   2.0,
			baseMHz: 1100.0,
			maxMHz:  2100.0,
		},
	}

	for i, want := range expectedCPUs {
		got := (*actual.Properties.Cpus)[i]
		require.NotNil(t, got.Architecture, "cpu[%d].architecture", i)
		assert.Equal(t, want.arch, *got.Architecture)
		assert.True(t, got.Architecture.Valid())

		require.NotNil(t, got.Class, "cpu[%d].class", i)
		assert.Equal(t, want.class, *got.Class)
		assert.True(t, got.Class.Valid())

		require.NotNil(t, got.Type, "cpu[%d].type", i)
		assert.Equal(t, want.cpuType, *got.Type)
		assert.True(t, got.Type.Valid())

		assert.Equal(t, want.cores, got.Cores)

		require.NotNil(t, got.Frequency, "cpu[%d].frequency", i)
		require.NotNil(t, got.Frequency.BaseMHz, "cpu[%d].frequency.baseMHz", i)
		assert.Equal(t, want.baseMHz, *got.Frequency.BaseMHz)
		require.NotNil(t, got.Frequency.MaxMHz, "cpu[%d].frequency.maxMHz", i)
		assert.Equal(t, want.maxMHz, *got.Frequency.MaxMHz)
	}

	// Cache: all four levels (L3, L2, L1d, L1i) and both allocationTypes (exclusive, shared)
	require.NotNil(t, actual.Properties.Cache)
	require.Len(t, *actual.Properties.Cache, 4)

	expectedCaches := []struct {
		level  clModels.DeviceCapabilitiesManifestPropertiesCacheLevel
		allocs []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes
		size   string
	}{
		{
			level: clModels.DeviceCapabilitiesManifestPropertiesCacheLevelL3,
			allocs: []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
				clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
				clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
			},
			size: "16384Ki",
		},
		{
			level: clModels.DeviceCapabilitiesManifestPropertiesCacheLevelL2,
			allocs: []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
				clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesExclusive,
			},
			size: "2048Ki",
		},
		{
			level: clModels.DeviceCapabilitiesManifestPropertiesCacheLevelL1d,
			allocs: []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
				clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
			},
			size: "48Ki",
		},
		{
			level: clModels.DeviceCapabilitiesManifestPropertiesCacheLevelL1i,
			allocs: []clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypes{
				clModels.DeviceCapabilitiesManifestPropertiesCacheAllocationTypesShared,
			},
			size: "32Ki",
		},
	}

	for i, want := range expectedCaches {
		got := (*actual.Properties.Cache)[i]
		assert.Equal(t, want.level, got.Level)
		assert.True(t, got.Level.Valid())
		assert.Equal(t, want.size, got.Size)
		assert.Equal(t, want.allocs, got.AllocationTypes)
		for _, alloc := range got.AllocationTypes {
			assert.True(t, alloc.Valid())
		}
	}

	// Memory: object with size and both bandwidthAllocationTypes (percent-throttling, rate-limiting)
	require.NotNil(t, actual.Properties.Memory)
	assert.Equal(t, "32Gi", actual.Properties.Memory.Size)
	require.NotNil(t, actual.Properties.Memory.BandwidthAllocationTypes)
	assert.Equal(t, []clModels.DeviceCapabilitiesManifestPropertiesMemoryBandwidthAllocationTypes{
		clModels.PercentThrottling,
		clModels.RateLimiting,
	}, *actual.Properties.Memory.BandwidthAllocationTypes)
	for _, bw := range *actual.Properties.Memory.BandwidthAllocationTypes {
		assert.True(t, bw.Valid())
	}

	// Workload: all four schedulingTypes (background, best-effort, deadline, real-time)
	require.NotNil(t, actual.Properties.Workload)
	require.NotNil(t, actual.Properties.Workload.SchedulingTypes)
	assert.Equal(t, []clModels.WorkloadSchedulingType{
		clModels.Background,
		clModels.BestEffort,
		clModels.Deadline,
		clModels.RealTime,
	}, *actual.Properties.Workload.SchedulingTypes)
	assert.Equal(t, []string{"background", "best-effort", "deadline", "real-time"}, []string{
		string((*actual.Properties.Workload.SchedulingTypes)[0]),
		string((*actual.Properties.Workload.SchedulingTypes)[1]),
		string((*actual.Properties.Workload.SchedulingTypes)[2]),
		string((*actual.Properties.Workload.SchedulingTypes)[3]),
	})
}

func TestCapabilitiesContract_FullRTSpecSerialization(t *testing.T) {
	const fullRTJSON = `{
		"properties": {
			"id": "full-rt-spec-dev-01",
			"vendor": "Margo RT Systems",
			"modelNumber": "RT-Hybrid-9500",
			"serialNumber": "SN-FULL-RT-01",
			"storage": "256Gi",
			"cpus": [
				{
					"architecture": "amd64",
					"class": "performance",
					"type": "isolated",
					"cores": 4,
					"frequency": {
						"baseMHz": 2600,
						"maxMHz": 5200
					}
				},
				{
					"architecture": "amd64",
					"class": "efficiency",
					"type": "shared",
					"cores": 8,
					"frequency": {
						"baseMHz": 1800,
						"maxMHz": 3900
					}
				},
				{
					"architecture": "arm64",
					"class": "low-power",
					"type": "shared",
					"cores": 2,
					"frequency": {
						"baseMHz": 1100,
						"maxMHz": 2100
					}
				}
			],
			"cache": [
				{
					"level": "L3",
					"allocationTypes": ["exclusive", "shared"],
					"size": "16384Ki"
				},
				{
					"level": "L2",
					"allocationTypes": ["exclusive"],
					"size": "2048Ki"
				},
				{
					"level": "L1d",
					"allocationTypes": ["shared"],
					"size": "48Ki"
				},
				{
					"level": "L1i",
					"allocationTypes": ["shared"],
					"size": "32Ki"
				}
			],
			"memory": {
				"size": "32Gi",
				"bandwidthAllocationTypes": ["percent-throttling", "rate-limiting"]
			},
			"workload": {
				"schedulingTypes": ["background", "best-effort", "deadline", "real-time"]
			},
			"supportedDeploymentTypes": ["helm", "compose"],
			"supportedRuntimes": ["oci"]
		},
		"labels": {
			"rt.profile": "full-spec",
			"rt.capable": true
		}
	}`

	t.Run("SBI DeviceCapabilitiesManifest strict JSON round-trip", func(t *testing.T) {
		var manifest clModels.DeviceCapabilitiesManifest
		dec := json.NewDecoder(strings.NewReader(fullRTJSON))
		dec.DisallowUnknownFields()
		require.NoError(t, dec.Decode(&manifest), "decoding full RT capabilities JSON must succeed without unknown fields")

		assertFullRTCapabilitiesManifest(t, &manifest, "full-rt-spec-dev-01")

		encoded, err := json.Marshal(&manifest)
		require.NoError(t, err)
		assert.JSONEq(t, fullRTJSON, string(encoded), "SBI marshal output must match canonical full RT JSON")
	})

	t.Run("Bidirectional SBI-to-NBI DeviceManifestResp capabilities round-trip", func(t *testing.T) {
		var sbiManifest clModels.DeviceCapabilitiesManifest
		require.NoError(t, json.Unmarshal([]byte(fullRTJSON), &sbiManifest))

		nbiResp := nbiModels.DeviceManifestResp{
			Id: p.Ptr("full-rt-spec-dev-01"),
			Spec: nbiModels.DeviceSpec{
				Capabilities: &sbiManifest,
			},
			State: nbiModels.DeviceState{
				Onboard: nbiModels.DeviceOnboardStatusONBOARDED,
			},
		}

		nbiJSON, err := json.Marshal(&nbiResp)
		require.NoError(t, err)

		var decodedNBI nbiModels.DeviceManifestResp
		require.NoError(t, json.Unmarshal(nbiJSON, &decodedNBI))
		require.NotNil(t, decodedNBI.Spec.Capabilities)

		// Exercise the production ConvertAtoB bridge used by DeviceMgmtVendor.listDevices
		roundTrippedSBI, err := ConvertAtoB[any, clModels.DeviceCapabilitiesManifest](decodedNBI.Spec.Capabilities)
		require.NoError(t, err)
		assertFullRTCapabilitiesManifest(t, roundTrippedSBI, "full-rt-spec-dev-01")

		reEncodedSBI, err := json.Marshal(roundTrippedSBI)
		require.NoError(t, err)
		assert.JSONEq(t, fullRTJSON, string(reEncodedSBI), "SBI -> NBI -> SBI capabilities JSON round-trip must be lossless")
	})

	t.Run("Bidirectional NBI-to-SBI DeviceConstraints and Workload enum round-trip", func(t *testing.T) {
		nbiConstraints := nbiModels.DeviceConstraints{
			CapacityRequirements: &nbiModels.CapacityRequirements{
				Cpu: &[]nbiModels.DeploymentCpuRequirement{
					{
						Name:  p.Ptr("rt-worker"),
						Cores: 4.0,
						Class: p.Ptr(nbiModels.Performance),
						Type:  p.Ptr(nbiModels.DeploymentCpuRequirementTypeIsolated),
					},
					{
						Name:  p.Ptr("housekeeping"),
						Cores: 2.0,
						Class: p.Ptr(nbiModels.Efficiency),
						Type:  p.Ptr(nbiModels.DeploymentCpuRequirementTypeShared),
					},
					{
						Name:  p.Ptr("telemetry"),
						Cores: 1.0,
						Class: p.Ptr(nbiModels.LowPower),
						Type:  p.Ptr(nbiModels.DeploymentCpuRequirementTypeShared),
					},
				},
				Cache: &[]nbiModels.DeploymentCacheRequirement{
					{Level: nbiModels.L3, Allocation: nbiModels.DeploymentCacheRequirementAllocationExclusive, Size: "8192Ki"},
					{Level: nbiModels.L2, Allocation: nbiModels.DeploymentCacheRequirementAllocationExclusive, Size: "1024Ki"},
					{Level: nbiModels.L1d, Allocation: nbiModels.DeploymentCacheRequirementAllocationShared, Size: "32Ki"},
					{Level: nbiModels.L1i, Allocation: nbiModels.DeploymentCacheRequirementAllocationShared, Size: "32Ki"},
				},
				Memory: &nbiModels.DeploymentMemoryRequirement{
					Size: "4Gi",
					BandwidthAllocation: &nbiModels.MemoryBandwidthAllocation{
						Unit:  nbiModels.Percent,
						Value: 50,
					},
				},
			},
		}

		sbiConstraints, err := ConvertAtoB[nbiModels.DeviceConstraints, clModels.DeviceConstraints](nbiConstraints)
		require.NoError(t, err)
		require.NotNil(t, sbiConstraints.CapacityRequirements)

		require.NotNil(t, sbiConstraints.CapacityRequirements.Cpu)
		require.Len(t, *sbiConstraints.CapacityRequirements.Cpu, 3)
		assert.Equal(t, clModels.DeploymentCpuRequirementClassPerformance, *(*sbiConstraints.CapacityRequirements.Cpu)[0].Class)
		assert.Equal(t, clModels.DeploymentCpuRequirementTypeIsolated, *(*sbiConstraints.CapacityRequirements.Cpu)[0].Type)
		assert.Equal(t, clModels.DeploymentCpuRequirementClassEfficiency, *(*sbiConstraints.CapacityRequirements.Cpu)[1].Class)
		assert.Equal(t, clModels.DeploymentCpuRequirementTypeShared, *(*sbiConstraints.CapacityRequirements.Cpu)[1].Type)
		assert.Equal(t, clModels.DeploymentCpuRequirementClassLowPower, *(*sbiConstraints.CapacityRequirements.Cpu)[2].Class)
		assert.Equal(t, clModels.DeploymentCpuRequirementTypeShared, *(*sbiConstraints.CapacityRequirements.Cpu)[2].Type)

		require.NotNil(t, sbiConstraints.CapacityRequirements.Cache)
		require.Len(t, *sbiConstraints.CapacityRequirements.Cache, 4)
		assert.Equal(t, clModels.DeploymentCacheRequirementLevelL3, (*sbiConstraints.CapacityRequirements.Cache)[0].Level)
		assert.Equal(t, clModels.DeploymentCacheRequirementAllocationExclusive, (*sbiConstraints.CapacityRequirements.Cache)[0].Allocation)
		assert.Equal(t, clModels.DeploymentCacheRequirementLevelL2, (*sbiConstraints.CapacityRequirements.Cache)[1].Level)
		assert.Equal(t, clModels.DeploymentCacheRequirementLevelL1d, (*sbiConstraints.CapacityRequirements.Cache)[2].Level)
		assert.Equal(t, clModels.DeploymentCacheRequirementAllocationShared, (*sbiConstraints.CapacityRequirements.Cache)[2].Allocation)
		assert.Equal(t, clModels.DeploymentCacheRequirementLevelL1i, (*sbiConstraints.CapacityRequirements.Cache)[3].Level)

		require.NotNil(t, sbiConstraints.CapacityRequirements.Memory)
		assert.Equal(t, "4Gi", sbiConstraints.CapacityRequirements.Memory.Size)
		require.NotNil(t, sbiConstraints.CapacityRequirements.Memory.BandwidthAllocation)
		assert.Equal(t, clModels.Percent, sbiConstraints.CapacityRequirements.Memory.BandwidthAllocation.Unit)
		assert.Equal(t, 50, sbiConstraints.CapacityRequirements.Memory.BandwidthAllocation.Value)

		// Reverse SBI -> NBI round-trip
		backToNBI, err := ConvertAtoB[clModels.DeviceConstraints, nbiModels.DeviceConstraints](*sbiConstraints)
		require.NoError(t, err)
		assert.Equal(t, nbiConstraints, *backToNBI, "NBI -> SBI -> NBI DeviceConstraints round-trip must match exactly")

		// Verify MBps memory bandwidth unit round-trip as well
		nbiMBps := nbiModels.DeploymentMemoryRequirement{
			Size: "2Gi",
			BandwidthAllocation: &nbiModels.MemoryBandwidthAllocation{
				Unit:  nbiModels.MBps,
				Value: 2500,
			},
		}
		sbiMBps, err := ConvertAtoB[nbiModels.DeploymentMemoryRequirement, clModels.DeploymentMemoryRequirement](nbiMBps)
		require.NoError(t, err)
		require.NotNil(t, sbiMBps.BandwidthAllocation)
		assert.Equal(t, clModels.MBps, sbiMBps.BandwidthAllocation.Unit)
		assert.Equal(t, 2500, sbiMBps.BandwidthAllocation.Value)

		// Verify all four WorkloadSchedulingType values bidirectionally between NBI and SBI
		workloadCases := []struct {
			name     string
			nbiVal   nbiModels.Workload
			wantType clModels.WorkloadSchedulingType
		}{
			{
				name:     "background",
				nbiVal:   nbiModels.Workload{Scheduling: p.Ptr(nbiModels.Background), Nice: p.Ptr(10)},
				wantType: clModels.Background,
			},
			{
				name:     "best-effort",
				nbiVal:   nbiModels.Workload{Scheduling: p.Ptr(nbiModels.BestEffort), Nice: p.Ptr(0)},
				wantType: clModels.BestEffort,
			},
			{
				name: "deadline",
				nbiVal: nbiModels.Workload{
					Scheduling: p.Ptr(nbiModels.Deadline),
					Deadline: &nbiModels.WorkloadDeadline{
						Deadline: p.Ptr(10000),
						Period:   p.Ptr(20000),
						Runtime:  p.Ptr(4000),
					},
				},
				wantType: clModels.Deadline,
			},
			{
				name:     "real-time",
				nbiVal:   nbiModels.Workload{Scheduling: p.Ptr(nbiModels.RealTime), Priority: p.Ptr(80)},
				wantType: clModels.RealTime,
			},
		}

		for _, wc := range workloadCases {
			t.Run(wc.name, func(t *testing.T) {
				sbiWorkload, err := ConvertAtoB[nbiModels.Workload, clModels.Workload](wc.nbiVal)
				require.NoError(t, err)
				require.NotNil(t, sbiWorkload.Scheduling)
				assert.Equal(t, wc.wantType, *sbiWorkload.Scheduling)
				assert.Equal(t, wc.name, string(*sbiWorkload.Scheduling))

				roundTrippedNBI, err := ConvertAtoB[clModels.Workload, nbiModels.Workload](*sbiWorkload)
				require.NoError(t, err)
				assert.Equal(t, wc.nbiVal, *roundTrippedNBI)
			})
		}
	})
}

func TestCapabilitiesContract_LegacyStringMemoryRejected(t *testing.T) {
	legacyPayloads := []struct {
		name      string
		memString string
	}{
		{name: "32Gi string", memString: "32Gi"},
		{name: "1024Mi string", memString: "1024Mi"},
	}

	for _, tc := range legacyPayloads {
		t.Run("json.Unmarshal rejects "+tc.name, func(t *testing.T) {
			rawPayload := fmt.Sprintf(`{
				"properties": {
					"id": "legacy-mem-dev-01",
					"vendor": "Legacy Vendor",
					"modelNumber": "M-100",
					"serialNumber": "SN-LEGACY-01",
					"memory": %q
				}
			}`, tc.memString)

			var manifest clModels.DeviceCapabilitiesManifest
			err := json.Unmarshal([]byte(rawPayload), &manifest)
			require.Error(t, err, "legacy string-formatted memory payload %q must fail unmarshaling", tc.memString)

			var typeErr *json.UnmarshalTypeError
			require.ErrorAs(t, err, &typeErr, "error must be a JSON type mismatch error")
			assert.Equal(t, "string", typeErr.Value)
			assert.Equal(t, "properties.memory", typeErr.Field)
		})

		t.Run("ConvertAtoB rejects "+tc.name, func(t *testing.T) {
			rawPayload := fmt.Sprintf(`{
				"properties": {
					"id": "legacy-mem-dev-01",
					"vendor": "Legacy Vendor",
					"modelNumber": "M-100",
					"serialNumber": "SN-LEGACY-01",
					"memory": %q
				}
			}`, tc.memString)

			var generic any
			require.NoError(t, json.Unmarshal([]byte(rawPayload), &generic))

			_, err := ConvertAtoB[any, clModels.DeviceCapabilitiesManifest](generic)
			require.Error(t, err, "ConvertAtoB must reject legacy string-formatted memory payload %q", tc.memString)

			var typeErr *json.UnmarshalTypeError
			require.ErrorAs(t, err, &typeErr, "error must wrap a JSON type mismatch error")
			assert.Equal(t, "string", typeErr.Value)
			assert.Equal(t, "properties.memory", typeErr.Field)
		})
	}
}
