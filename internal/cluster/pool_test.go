package cluster

import (
	"sync"
	"testing"

	"github.com/hejw/likedocker/internal/core/taskstate"
	"github.com/hejw/likedocker/internal/driver"
	"github.com/hejw/likedocker/internal/policy"
)

func TestWarmPoolClaimAdmission(t *testing.T) {
	st := testStore(t)
	st.limits.User = 1
	ctx := t.Context()
	s := &server{store: st, cfg: ServerConfig{
		Templates: map[string]SandboxTemplate{"build": {Version: "1", TTLSeconds: 600, Spec: Spec{Storage: "nfs", Network: driver.NetEgress, Policy: &policy.Policy{Version: 1, Network: "egress", AllowDomains: []string{"api.github.com"}, Secrets: []string{"GITHUB"}}}}},
		WarmPools: map[string]SandboxWarmPool{"workers": {Template: "build", Replicas: 1}},
	}}
	if err := s.configurePools(ctx, st); err != nil {
		t.Fatal(err)
	}
	pool := s.pools
	if err := pool.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	r := vmReport()
	if err := st.heartbeat(ctx, "a", r); err != nil {
		t.Fatal(err)
	}
	if placed, err := st.place(ctx); err != nil || placed {
		t.Fatal("placed on incompatible worker", err)
	}
	offer := r.Backends[driver.MicroVM]
	offer.WarmClaims = true
	offer.Policy = true
	r.Backends[driver.MicroVM] = offer
	if err := st.heartbeat(ctx, "a", r); err != nil {
		t.Fatal(err)
	}
	if placed, err := st.place(ctx); err != nil || !placed {
		t.Fatal("idle instance not placed", err)
	}
	var id string
	if err := st.db.QueryRow("SELECT sandbox_id FROM lksb_warm_members").Scan(&id); err != nil {
		t.Fatal(err)
	}
	warm, err := st.task(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if warm.Tenant != poolTenant || warm.Spec.Workspace != "" || len(warm.Spec.Policy.Secrets) != 0 {
		t.Fatal(warm)
	}
	warm.Provisioned = true
	if err = st.transition(ctx, warm, taskstate.Running, ""); err != nil {
		t.Fatal(err)
	}
	alice, bob := Principal{Tenant: "red", Owner: "alice"}, Principal{Tenant: "blue", Owner: "bob"}
	claim := SandboxClaim{Template: "build", Workspace: "project"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			v, hot, e := pool.claim(ctx, alice, "same", claim)
			if e != nil || !hot || v.ID != id || v.Tenant != "red" || v.Owner != "alice" || v.State != bindingState || len(v.Spec.Policy.Secrets) != 1 || v.Spec.Workspace != "project" {
				t.Error(v, hot, e)
			}
		})
	}
	wg.Wait()
	_, _, err = pool.claim(ctx, alice, "over", claim)
	requireCode(t, err, 429)
	_, _, err = pool.claim(ctx, alice, "same", SandboxClaim{Template: "build", Workspace: "other"})
	requireCode(t, err, 409)
	v, hot, err := pool.claim(ctx, bob, "cold", claim)
	if err != nil || hot || v.State != taskstate.Queued || v.ID == id {
		t.Fatal(v, hot, err)
	}
	if _, err = st.db.Exec("UPDATE lksb_sandbox_claims SET expires_at=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	if err = pool.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	v, err = st.task(ctx, v.ID)
	if err != nil || !v.Deleting || v.State != taskstate.Deleted {
		t.Fatal(v, err)
	}
	v, err = st.task(ctx, id)
	if err != nil || !v.Deleting {
		t.Fatal(v, err)
	}
	var spare int
	if err = st.db.QueryRow("SELECT count(*) FROM lksb_warm_members").Scan(&spare); err != nil || spare != 1 {
		t.Fatal(spare, err)
	}
}

func TestWarmPoolReplacesOfflineMember(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	controller := &server{store: st, cfg: ServerConfig{Templates: map[string]SandboxTemplate{"build": {Version: "v1", Spec: Spec{Storage: "nfs"}}},
		WarmPools: map[string]SandboxWarmPool{"spare": {Template: "build", Replicas: 1}}}}
	if err := controller.configurePools(ctx, st); err != nil {
		t.Fatal(err)
	}
	r := vmReport()
	off := r.Backends[driver.MicroVM]
	off.WarmClaims = true
	r.Backends[driver.MicroVM] = off
	if err := st.heartbeat(ctx, "a", r); err != nil {
		t.Fatal(err)
	}
	if err := controller.pools.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.place(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var first string
	if err := st.db.QueryRow("SELECT sandbox_id FROM lksb_warm_members").Scan(&first); err != nil {
		t.Fatal(err)
	}
	original, err := st.task(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	original.Provisioned = true
	if err = st.transition(ctx, original, taskstate.Running, ""); err != nil {
		t.Fatal(err)
	}
	if _, err = st.db.Exec("UPDATE lksb_nodes SET seen=now()-interval '1 hour' WHERE id='a'"); err != nil {
		t.Fatal(err)
	}
	if err = st.heartbeat(ctx, "b", r); err != nil {
		t.Fatal(err)
	}
	if err = controller.pools.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.place(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err = controller.pools.maintain(ctx); err != nil {
		t.Fatal(err)
	}
	original, err = st.task(ctx, first)
	if err != nil || !original.Deleting {
		t.Fatal(original, err)
	}
	var online int
	if err = st.db.QueryRow("SELECT count(*) FROM lksb_tasks WHERE NOT deleting AND node_id='b' AND state='starting'").Scan(&online); err != nil || online != 1 {
		t.Fatal(online, err)
	}
}
