package models

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/equinor/radix-operator/pkg/apis/config"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type componentRuntimeScenario struct {
	runtime *radixv1.Runtime
	want    *Runtime
}

func componentRuntimeScenarios() (config.RuntimeConfig, map[string]componentRuntimeScenario) {
	cfg := config.RuntimeConfig{
		DefaultArchitecture: "amd64",
		Architectures: map[string]config.ArchitectureSpec{
			"amd64": {},
			"arm64": {},
		},
		NodeTypes: map[string]config.NodeTypeConfig{
			"amd64-node": {Architecture: "amd64"},
			"arm64-node": {Architecture: "arm64"},
		},
	}

	return cfg, map[string]componentRuntimeScenario{
		"runtime unset": {want: &Runtime{Architecture: "amd64"}},
		"runtime empty": {runtime: &radixv1.Runtime{}, want: &Runtime{Architecture: "amd64"}},
		"amd64 architecture": {
			runtime: &radixv1.Runtime{Architecture: "amd64"}, want: &Runtime{Architecture: "amd64"},
		},
		"arm64 architecture": {
			runtime: &radixv1.Runtime{Architecture: "arm64"}, want: &Runtime{Architecture: "arm64"},
		},
		"empty node type": {
			runtime: &radixv1.Runtime{NodeType: new("")}, want: &Runtime{Architecture: "amd64"},
		},
		"amd64 architecture and empty node type": {
			runtime: &radixv1.Runtime{Architecture: "amd64", NodeType: new("")}, want: &Runtime{Architecture: "amd64"},
		},
		"arm64 architecture and empty node type": {
			runtime: &radixv1.Runtime{Architecture: "arm64", NodeType: new("")}, want: &Runtime{Architecture: "arm64"},
		},
		"amd64 node type": {
			runtime: &radixv1.Runtime{NodeType: new("amd64-node")}, want: &Runtime{Architecture: "amd64", NodeType: "amd64-node"},
		},
		"amd64 architecture and amd64 node type": {
			runtime: &radixv1.Runtime{Architecture: "amd64", NodeType: new("amd64-node")}, want: &Runtime{Architecture: "amd64", NodeType: "amd64-node"},
		},
		"arm64 architecture and amd64 node type": {
			runtime: &radixv1.Runtime{Architecture: "arm64", NodeType: new("amd64-node")}, want: &Runtime{Architecture: "amd64", NodeType: "amd64-node"},
		},
		"arm64 node type": {
			runtime: &radixv1.Runtime{NodeType: new("arm64-node")}, want: &Runtime{Architecture: "arm64", NodeType: "arm64-node"},
		},
		"amd64 architecture and arm64 node type": {
			runtime: &radixv1.Runtime{Architecture: "amd64", NodeType: new("arm64-node")}, want: &Runtime{Architecture: "arm64", NodeType: "arm64-node"},
		},
		"arm64 architecture and arm64 node type": {
			runtime: &radixv1.Runtime{Architecture: "arm64", NodeType: new("arm64-node")}, want: &Runtime{Architecture: "arm64", NodeType: "arm64-node"},
		},
	}
}

func Test_ComponentBuilder_BuildComponent_Runtime(t *testing.T) {
	cfg, scenarios := componentRuntimeScenarios()
	for name, scenario := range scenarios {
		for componentType, component := range map[string]radixv1.RadixCommonDeployComponent{
			"component": &radixv1.RadixDeployComponent{Runtime: scenario.runtime},
			"job":       &radixv1.RadixDeployJobComponent{Runtime: scenario.runtime},
		} {
			t.Run(name+"/"+componentType, func(t *testing.T) {
				t.Parallel()
				actual, err := NewComponentBuilder(&radixv1.RadixDeployment{}, cfg).
					WithComponent(component).BuildComponent()

				require.NoError(t, err)
				require.NotNil(t, actual)
				assert.Equal(t, scenario.want, actual.Runtime)
			})
		}
	}
}

func Test_ComponentBuilder_BuildComponentSummary_Runtime(t *testing.T) {
	cfg, scenarios := componentRuntimeScenarios()
	for name, scenario := range scenarios {
		for componentType, component := range map[string]radixv1.RadixCommonDeployComponent{
			"component": &radixv1.RadixDeployComponent{Runtime: scenario.runtime},
			"job":       &radixv1.RadixDeployJobComponent{Runtime: scenario.runtime},
		} {
			t.Run(name+"/"+componentType, func(t *testing.T) {
				t.Parallel()
				actual, err := NewComponentBuilder(&radixv1.RadixDeployment{}, cfg).
					WithComponent(component).BuildComponentSummary()

				require.NoError(t, err)
				require.NotNil(t, actual)
				assert.Equal(t, scenario.want, actual.Runtime)
			})
		}
	}
}

func Test_nextCronRun(t *testing.T) {
	t.Run("nil cron schedule is unset", func(t *testing.T) {
		t.Parallel()
		assert.True(t, nextCronRun(nil).IsZero())
	})

	t.Run("empty schedules are unset", func(t *testing.T) {
		t.Parallel()
		assert.True(t, nextCronRun(&radixv1.CronSchedule{Schedules: []string{}}).IsZero())
	})

	t.Run("all invalid schedules are unset", func(t *testing.T) {
		t.Parallel()
		assert.True(t, nextCronRun(&radixv1.CronSchedule{Schedules: []string{"not-a-cron", "still bad"}}).IsZero())
	})

	t.Run("invalid timezone is unset", func(t *testing.T) {
		t.Parallel()
		schedule := &radixv1.CronSchedule{Schedules: []string{"* * * * *"}, TimeZone: "Not/AZone"}
		assert.True(t, nextCronRun(schedule).IsZero())
	})

	t.Run("valid schedule returns next run in UTC", func(t *testing.T) {
		t.Parallel()
		before := time.Now()
		got := nextCronRun(&radixv1.CronSchedule{Schedules: []string{"* * * * *"}})

		require.False(t, got.IsZero())
		assert.Equal(t, time.UTC, got.Location())
		assert.False(t, got.Before(before))
		assert.True(t, got.Before(before.Add(2*time.Minute)))
	})

	t.Run("earliest schedule is chosen", func(t *testing.T) {
		t.Parallel()
		before := time.Now()
		// "0 0 1 1 *" runs once a year, "* * * * *" runs every minute - the latter is always sooner.
		got := nextCronRun(&radixv1.CronSchedule{Schedules: []string{"0 0 1 1 *", "* * * * *"}})

		require.False(t, got.IsZero())
		assert.True(t, got.Before(before.Add(2*time.Minute)))
	})

	t.Run("invalid schedules are skipped when a valid one exists", func(t *testing.T) {
		t.Parallel()
		before := time.Now()
		got := nextCronRun(&radixv1.CronSchedule{Schedules: []string{"garbage", "* * * * *"}})

		require.False(t, got.IsZero())
		assert.True(t, got.Before(before.Add(2*time.Minute)))
	})

	t.Run("timezone is honored", func(t *testing.T) {
		t.Parallel()
		utc := nextCronRun(&radixv1.CronSchedule{Schedules: []string{"0 12 * * *"}, TimeZone: "UTC"})
		ny := nextCronRun(&radixv1.CronSchedule{Schedules: []string{"0 12 * * *"}, TimeZone: "America/New_York"})

		require.False(t, utc.IsZero())
		require.False(t, ny.IsZero())
		// Noon UTC and noon New York are different instants, so their UTC clock hours differ.
		assert.NotEqual(t, utc.UTC().Hour(), ny.UTC().Hour())
	})
}

func Test_ComponentBuilder_NextRun(t *testing.T) {
	rd := &radixv1.RadixDeployment{}
	jobComponent := &radixv1.RadixDeployJobComponent{Name: "job", Image: "job_image"}

	t.Run("next run is set for a cron job", func(t *testing.T) {
		t.Parallel()
		component, err := NewComponentBuilder(rd, config.RuntimeConfig{}).
			WithComponent(jobComponent).
			WithNextCronRun(&radixv1.CronSchedule{Schedules: []string{"* * * * *"}}).
			BuildComponent()

		require.NoError(t, err)
		assert.False(t, component.NextRun.IsZero())

		data, err := json.Marshal(component)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"nextRun":`)
	})

	t.Run("next run is omitted when no cron is configured", func(t *testing.T) {
		t.Parallel()
		component, err := NewComponentBuilder(rd, config.RuntimeConfig{}).
			WithComponent(jobComponent).
			WithNextCronRun(nil).
			BuildComponent()

		require.NoError(t, err)
		assert.True(t, component.NextRun.IsZero())

		data, err := json.Marshal(component)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "nextRun")
	})

	t.Run("next run is omitted when never set", func(t *testing.T) {
		t.Parallel()
		component, err := NewComponentBuilder(rd, config.RuntimeConfig{}).
			WithComponent(jobComponent).
			BuildComponent()

		require.NoError(t, err)
		assert.True(t, component.NextRun.IsZero())

		data, err := json.Marshal(component)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "nextRun")
	})
}

func Test_ComponentBuilder_CronSchedules(t *testing.T) {
	rd := &radixv1.RadixDeployment{}
	jobComponent := &radixv1.RadixDeployJobComponent{Name: "job", Image: "job_image"}

	t.Run("cron schedules set", func(t *testing.T) {
		t.Parallel()
		schedules := []string{"0 0 * * *", "*/5 * * * *"}
		component, err := NewComponentBuilder(rd, config.RuntimeConfig{}).
			WithComponent(jobComponent).
			WithCronSchedules(schedules).
			BuildComponent()

		require.NoError(t, err)
		assert.Equal(t, schedules, component.CronSchedules)

		data, err := json.Marshal(component)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"cronSchedules":["0 0 * * *","*/5 * * * *"]`)
	})

	t.Run("empty but set cron schedules render as []", func(t *testing.T) {
		t.Parallel()
		component, err := NewComponentBuilder(rd, config.RuntimeConfig{}).
			WithComponent(jobComponent).
			WithCronSchedules([]string{}).
			BuildComponent()

		require.NoError(t, err)
		assert.Equal(t, []string{}, component.CronSchedules)

		data, err := json.Marshal(component)
		require.NoError(t, err)
		assert.Contains(t, string(data), `"cronSchedules":[]`)
	})

	t.Run("nil is omitted from json when not set", func(t *testing.T) {
		t.Parallel()
		component, err := NewComponentBuilder(rd, config.RuntimeConfig{}).
			WithComponent(jobComponent).
			BuildComponent()

		require.NoError(t, err)
		assert.Nil(t, component.CronSchedules)

		data, err := json.Marshal(component)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "cronSchedules")
	})
}
