package api

import (
	"encoding/json"
	"testing"
)

// FixMemoryBounds translates the deprecated total-memory fields into per-replica bounds only when the
// per-replica band is absent; for a service that already carries the replica band (min/max replicas) it must
// leave the per-replica memory untouched and fabricate no total-memory fields.
func TestFixMemoryBounds_horizontalNoOp(t *testing.T) {
	s := Service{
		MinReplicas:        intPtr(2),
		MaxReplicas:        intPtr(6),
		MinReplicaMemoryGb: intPtr(16),
		MaxReplicaMemoryGb: intPtr(16),
	}
	s.FixMemoryBounds()

	if s.MinReplicaMemoryGb == nil || *s.MinReplicaMemoryGb != 16 ||
		s.MaxReplicaMemoryGb == nil || *s.MaxReplicaMemoryGb != 16 {
		t.Errorf("FixMemoryBounds altered the per-replica memory of a banded service: min=%v max=%v", s.MinReplicaMemoryGb, s.MaxReplicaMemoryGb)
	}
	if s.MinTotalMemoryGb != nil || s.MaxTotalMemoryGb != nil {
		t.Errorf("FixMemoryBounds fabricated total-memory fields: min=%v max=%v", s.MinTotalMemoryGb, s.MaxTotalMemoryGb)
	}
}

// dataWarehouseName is only sent when it is set: the create payload must omit the key, not send null.
func TestServiceJSON_DataWarehouseName(t *testing.T) {
	name := "analytics"
	for _, tc := range []struct {
		desc    string
		service Service
		want    any
		present bool
	}{
		{desc: "set", service: Service{DataWarehouseName: &name}, want: "analytics", present: true},
		{desc: "unset", service: Service{}, present: false},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			rb, err := json.Marshal(tc.service)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var m map[string]any
			if err := json.Unmarshal(rb, &m); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			got, ok := m["dataWarehouseName"]
			if ok != tc.present || got != tc.want {
				t.Errorf("dataWarehouseName = %v (present %v); want %v (present %v)", got, ok, tc.want, tc.present)
			}
		})
	}
}
