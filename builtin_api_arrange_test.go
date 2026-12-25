package main

import (
	"context"
	"testing"

	"fg-b/internal/browserapi"
)

func TestControllerArrangeWindowsSelectionAndValidation(t *testing.T) {
	a := newTestApp()
	a.snapshotEnvs([]envRow{
		{RecordID: 1, ProfileName: "e1", Mode: "cli"},
		{RecordID: 2, ProfileName: "e2", Mode: "cli"},
		{RecordID: 3, ProfileName: "e3", Mode: "api"}, // non-cli ignored
		{RecordID: 4, ProfileName: "e4", Mode: "cli"},
	})
	a.procs.set(1, &fakePIDProc{pid: 11111})
	a.procs.set(4, &noPIDProc{})             // tracked but no PID -> not matched
	c := &builtinAPIController{app: a}
	ctx := context.Background()

	// Empty IDs -> all running local CLI windows with valid PID (only env 1).
	res, err := c.ArrangeWindows(ctx, browserapi.ArrangeRequest{Mode: "auto_grid"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Matched != 1 || len(res.Rects) != 1 {
		t.Fatalf("expected Matched=1 with 1 rect, got %+v", res)
	}
	if res.Rects[0].W <= 0 || res.Rects[0].H <= 0 {
		t.Errorf("expected positive computed rect, got %+v", res.Rects[0])
	}

	// Explicit IDs: only env 1 is matched; unknown/untracked IDs skipped (idempotent).
	res, err = c.ArrangeWindows(ctx, browserapi.ArrangeRequest{
		EnvironmentIDs: []int64{2, 4, 99}, Mode: "grid",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Matched != 0 || res.Arranged != 0 || len(res.Rects) != 0 {
		t.Fatalf("expected Matched=0 for non-tracked ids, got %+v", res)
	}

	// Invalid mode -> HTTP 400 error.
	_, err = c.ArrangeWindows(ctx, browserapi.ArrangeRequest{Mode: "bogus"})
	if ae, ok := err.(*browserapi.Error); !ok || ae.Status != 400 {
		t.Fatalf("expected 400 browserapi.Error for bad mode, got %v", err)
	}

	// Invalid geometry -> HTTP 400 error even with 0 matched targets.
	badW := 50
	_, err = c.ArrangeWindows(ctx, browserapi.ArrangeRequest{EnvironmentIDs: []int64{99}, Mode: "grid", Width: &badW})
	if ae, ok := err.(*browserapi.Error); !ok || ae.Status != 400 {
		t.Fatalf("expected 400 for invalid width, got %v", err)
	}

	// Minimize mode returns non-nil empty rects list.
	res, err = c.ArrangeWindows(ctx, browserapi.ArrangeRequest{Mode: "minimize"})
	if err != nil || res.Rects == nil {
		t.Fatalf("minimize mode failed or nil rects: %+v err=%v", res, err)
	}
}
