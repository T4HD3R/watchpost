package app_test

import (
	"context"
	"net/http"
	"testing"
)

func verifyGitOps(t *testing.T, ctx context.Context, base, key, root string) {
	t.Helper()
	url := base + "/api/v1/gitops/"
	spec := map[string]any{"apiVersion": "watchpost.dev/v1", "watch_sources": []any{map[string]any{"name": "rehearsal-source", "path": root, "enabled": false}}}
	body := map[string]any{"spec": spec}
	plan := doJSONContext(t, ctx, url+"diff", "POST", key, body)
	if plan.StatusCode != 200 || len(plan.JSON["changes"].([]any)) != 1 {
		t.Fatalf("diff: %s", plan.Body)
	}
	body["plan_hash"] = "old"
	if x := doJSONContext(t, ctx, url+"apply", "POST", key, body); x.StatusCode != 409 {
		t.Fatalf("stale plan accepted: %s", x.Body)
	}
	body["plan_hash"] = plan.JSON["plan_hash"]
	if x := doJSONContext(t, ctx, url+"apply", "POST", key, body); x.StatusCode != 200 {
		t.Fatalf("apply: %s", x.Body)
	}
	if x := doJSONContext(t, ctx, url+"diff", "POST", key, body); x.StatusCode != 200 || len(x.JSON["changes"].([]any)) != 0 {
		t.Fatalf("non-idempotent: %s", x.Body)
	}
	if x := doJSONContext(t, ctx, url+"apply", "POST", key, body); x.StatusCode != 409 {
		t.Fatal("old revision reused")
	}
	if x := doJSONContext(t, ctx, url+"export", http.MethodGet, key, nil); x.StatusCode != 200 || x.JSON["apiVersion"] != "watchpost.dev/v1" {
		t.Fatalf("export: %s", x.Body)
	}
	sample := doJSONContext(t, ctx, base+"/api/v1/demo/delivery", "POST", key, map[string]bool{"apply": true})
	if sample.StatusCode != 200 || sample.JSON["external_send"] != false {
		t.Fatalf("sample: %s", sample.Body)
	}
	id := sample.JSON["delivery_id"].(string)
	if x := doJSONContext(t, ctx, base+"/api/v1/deliveries/"+id+"/diagnose", "GET", key, nil); x.StatusCode != 200 || x.JSON["retained_files"].(float64) != 1 {
		t.Fatalf("diagnose: %s", x.Body)
	}
	b := map[string]any{"ids": []string{id}}
	x := doJSONContext(t, ctx, base+"/api/v1/deliveries/bulk-cancel", "POST", key, b)
	if x.StatusCode != 200 {
		t.Fatalf("bulk preview: %s", x.Body)
	}
	b["apply"] = true
	b["plan_hash"] = "bad"
	if y := doJSONContext(t, ctx, base+"/api/v1/deliveries/bulk-cancel", "POST", key, b); y.StatusCode != 409 {
		t.Fatal("invalid selection accepted")
	}
	b["plan_hash"] = x.JSON["plan_hash"]
	if y := doJSONContext(t, ctx, base+"/api/v1/deliveries/bulk-cancel", "POST", key, b); y.StatusCode != 200 {
		t.Fatalf("bulk commit: %s", y.Body)
	}
}
