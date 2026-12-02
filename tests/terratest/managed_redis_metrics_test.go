package acceptance

import (
	"encoding/json"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type shardIdentity struct {
	instance, shard, slots string
}

type shardPoint struct {
	shardIdentity
	role string
	at   time.Time
}

// Shard is the Redis shard UID. InstanceId identifies the hosting VM, which
// may change in a resize. Require both UIDs to exchange roles for the same slots.
func observedPromotion(points []shardPoint, start, end time.Time) bool {
	type roles struct {
		primary map[string]bool
		replica map[string]bool
	}
	type pair struct{ primary, replica string }
	sort.Slice(points, func(i, j int) bool { return points[i].at.Before(points[j].at) })
	last := make(map[string]pair)
	for len(points) > 0 {
		at := points[0].at
		bucket := make(map[string]roles)
		for len(points) > 0 && points[0].at.Equal(at) {
			p := points[0]
			points = points[1:]
			r, ok := bucket[p.slots]
			if !ok {
				r = roles{make(map[string]bool), make(map[string]bool)}
				bucket[p.slots] = r
			}
			switch p.role {
			case "primary":
				r.primary[p.shard] = true
			case "replica":
				r.replica[p.shard] = true
			}
		}
		for slots, r := range bucket {
			prev, ok := last[slots]
			if ok && !at.Before(start) && !at.After(end) && r.primary[prev.replica] && r.replica[prev.primary] {
				return true
			}
			// Mixed minute buckets can contain both states. Only a clear pair
			// can establish the preceding roles for a subsequent observation.
			delete(last, slots)
			if len(r.primary) == 1 && len(r.replica) == 1 {
				for primary := range r.primary {
					for replica := range r.replica {
						if primary != replica {
							last[slots] = pair{primary, replica}
						}
					}
				}
			}
		}
	}
	return false
}

func TestRoleTransitionEvidence(t *testing.T) {
	before := time.Unix(0, 0).UTC()
	after := before.Add(time.Minute)
	first := shardIdentity{"1", "1", "0-16383"}
	second := shardIdentity{"2", "2", "0-16383"}
	initial := []shardPoint{{first, "primary", before}, {second, "replica", before}}
	check := func(extra ...shardPoint) bool {
		return observedPromotion(append(append([]shardPoint(nil), initial...), extra...), after, after.Add(time.Minute))
	}
	movedFirst := shardIdentity{"4", "1", "0-16383"}
	movedSecond := shardIdentity{"3", "2", "0-16383"}
	require.True(t, check(shardPoint{second, "primary", after}, shardPoint{first, "replica", after}))
	require.True(t, check(shardPoint{movedSecond, "primary", after}, shardPoint{movedFirst, "replica", after}))
	require.False(t, check(shardPoint{movedFirst, "primary", after}, shardPoint{movedSecond, "replica", after}))
	require.False(t, check(shardPoint{second, "primary", after}))
	require.False(t, check(shardPoint{second, "primary", before.Add(30 * time.Second)}, shardPoint{first, "replica", before.Add(30 * time.Second)}, shardPoint{second, "primary", after}, shardPoint{first, "replica", after}))
}

func TestManagedRedisPrimaryPromotion(t *testing.T) {
	if os.Getenv("GAIA_AMR_PROMOTION_LIVE") != "1" {
		t.Skip("requires Azure Monitor telemetry for a completed HA rehearsal")
	}
	id := variable(t, "GAIA_AMR_RESOURCE_ID")
	parse := func(key string) time.Time {
		ts, err := time.Parse(time.RFC3339, variable(t, key))
		require.NoError(t, err)
		return ts.UTC()
	}
	start, end := parse("GAIA_AMR_CHANGE_START"), parse("GAIA_AMR_CHANGE_END")
	require.True(t, end.After(start) && end.Sub(start) < time.Hour, "provide a bounded UTC change window")
	// Minute timestamps identify the beginning of each aggregation bucket.
	start = start.Truncate(time.Minute)
	end = end.Truncate(time.Minute)
	raw, err := exec.CommandContext(t.Context(), "az", "monitor", "metrics", "list", "--resource", id,
		"--metrics", "ShardKeyCount", "--aggregation", "Maximum", "--interval", "PT1M", "--top", "200",
		"--filter", "InstanceId eq '*' and Slots eq '*' and Shard eq '*' and Role eq '*'",
		"--start-time", start.Add(-5*time.Minute).Format(time.RFC3339), "--end-time", end.Add(time.Minute).Format(time.RFC3339), "-o", "json").Output()
	require.NoError(t, err)
	var response struct {
		Value []struct {
			Timeseries []struct {
				MetadataValues []struct {
					Name  struct{ Value string }
					Value string
				}
				Data []struct {
					TimeStamp time.Time
					Maximum   *float64
				}
			}
		}
	}
	require.NoError(t, json.Unmarshal(raw, &response))
	var points []shardPoint
	for _, metric := range response.Value {
		for _, series := range metric.Timeseries {
			dims := map[string]string{}
			for _, d := range series.MetadataValues {
				dims[strings.ToLower(d.Name.Value)] = d.Value
			}
			identity := shardIdentity{dims["instanceid"], dims["shard"], dims["slots"]}
			if identity.instance == "" || identity.shard == "" || identity.slots == "" {
				continue
			}
			for _, d := range series.Data {
				if d.Maximum != nil {
					points = append(points, shardPoint{identity, strings.ToLower(dims["role"]), d.TimeStamp.UTC()})
				}
			}
		}
	}
	require.NotEmpty(t, points, "no shard samples available; allow time for Azure Monitor ingestion")
	require.True(t, observedPromotion(points, start, end), "no sampled exchange of primary and replica shard UIDs for the same slots during this window")
}
