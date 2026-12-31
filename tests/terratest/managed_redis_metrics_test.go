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

type shardRoles struct {
	primary map[string]bool
	replica map[string]bool
}

type shardPair struct{ primary, replica string }

// Mixed minute buckets can contain both states. Only a clear pair can
// establish the preceding roles for a subsequent observation.
func (r shardRoles) distinctPair() (shardPair, bool) {
	if len(r.primary) != 1 || len(r.replica) != 1 {
		return shardPair{}, false
	}
	for primary := range r.primary {
		for replica := range r.replica {
			return shardPair{primary, replica}, primary != replica
		}
	}
	return shardPair{}, false
}

func rolesBySlot(points []shardPoint) map[string]shardRoles {
	bucket := make(map[string]shardRoles)
	for _, p := range points {
		r, ok := bucket[p.slots]
		if !ok {
			r = shardRoles{make(map[string]bool), make(map[string]bool)}
			bucket[p.slots] = r
		}
		switch p.role {
		case "primary":
			r.primary[p.shard] = true
		case "replica":
			r.replica[p.shard] = true
		}
	}
	return bucket
}

// Shard is the Redis shard UID. InstanceId identifies the hosting VM, which
// may change in a resize. Require both UIDs to exchange roles for the same slots.
func observedPromotion(points []shardPoint, start, end time.Time) bool {
	sort.Slice(points, func(i, j int) bool { return points[i].at.Before(points[j].at) })
	last := make(map[string]shardPair)
	for len(points) > 0 {
		at := points[0].at
		next := 1
		for next < len(points) && points[next].at.Equal(at) {
			next++
		}
		for slots, r := range rolesBySlot(points[:next]) {
			prev, ok := last[slots]
			if ok && !at.Before(start) && !at.After(end) && r.primary[prev.replica] && r.replica[prev.primary] {
				return true
			}
			if pair, valid := r.distinctPair(); valid {
				last[slots] = pair
			} else {
				delete(last, slots)
			}
		}
		points = points[next:]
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
	require.False(t, check(shardPoint{second, "primary", after.Add(2 * time.Minute)}, shardPoint{first, "replica", after.Add(2 * time.Minute)}))
	require.False(t, check(shardPoint{second, "primary", before}, shardPoint{second, "primary", after}, shardPoint{first, "replica", after}))
	other := shardIdentity{"1", "1", "0-8191"}
	require.False(t, check(shardPoint{second, "primary", after}, shardPoint{other, "replica", after}))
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
	points := parseShardPoints(t, raw)
	require.NotEmpty(t, points, "no shard samples available; allow time for Azure Monitor ingestion")
	require.True(t, observedPromotion(points, start, end), "no sampled exchange of primary and replica shard UIDs for the same slots during this window")
}

type shardSeries struct {
	MetadataValues []struct {
		Name  struct{ Value string }
		Value string
	}
	Data []struct {
		TimeStamp time.Time
		Maximum   *float64
	}
}

func (series shardSeries) points() []shardPoint {
	dims := map[string]string{}
	for _, d := range series.MetadataValues {
		dims[strings.ToLower(d.Name.Value)] = d.Value
	}
	identity := shardIdentity{dims["instanceid"], dims["shard"], dims["slots"]}
	if identity.instance == "" || identity.shard == "" || identity.slots == "" {
		return nil
	}
	var points []shardPoint
	for _, d := range series.Data {
		if d.Maximum != nil {
			points = append(points, shardPoint{identity, strings.ToLower(dims["role"]), d.TimeStamp.UTC()})
		}
	}
	return points
}

func parseShardPoints(t *testing.T, raw []byte) []shardPoint {
	t.Helper()
	var response struct {
		Value []struct{ Timeseries []shardSeries }
	}
	require.NoError(t, json.Unmarshal(raw, &response))
	var points []shardPoint
	for _, metric := range response.Value {
		for _, series := range metric.Timeseries {
			points = append(points, series.points()...)
		}
	}
	return points
}

func TestParseShardPoints(t *testing.T) {
	sample := []byte(`{"value":[{"timeseries":[
		{"metadataValues":[
			{"name":{"value":"InstanceId"},"value":"vm1"},
			{"name":{"value":"Role"},"value":"Primary"},
			{"name":{"value":"Shard"},"value":"left"},
			{"name":{"value":"Slots"},"value":"0-8191"}],
		 "data":[{"timeStamp":"2026-01-01T00:00:00Z","maximum":0},{"timeStamp":"2026-01-01T00:01:00Z","maximum":null}]},
		{"metadataValues":[],"data":[{"timeStamp":"2026-01-01T00:00:00Z","maximum":42}]}
	]}]}`)
	expected := shardPoint{shardIdentity{"vm1", "left", "0-8191"}, "primary", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	require.Equal(t, []shardPoint{expected}, parseShardPoints(t, sample))
}
