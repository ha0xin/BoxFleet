package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/haoxin/boxfleet/internal/model"
)

func TestAdminNodeTrafficQuotaRoundTripAndSort(t *testing.T) {
	ctx := context.Background()
	store := openAPITestDB(t)

	nodeA, err := store.CreateNode(ctx, "node-a", "198.51.100.1")
	if err != nil {
		t.Fatal(err)
	}
	nodeB, err := store.CreateNode(ctx, "node-b", "198.51.100.2")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if err := store.RecordTrafficReport(ctx, model.TrafficReport{
		NodeName:    nodeA.Name,
		AgentBootID: "boot-a",
		Sequence:    1,
		ReportedAt:  now,
		HostNetwork: &model.HostNetworkDelta{RxBytesDelta: 100, TxBytesDelta: 300, ObservedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordTrafficReport(ctx, model.TrafficReport{
		NodeName:    nodeB.Name,
		AgentBootID: "boot-b",
		Sequence:    1,
		ReportedAt:  now,
		HostNetwork: &model.HostNetworkDelta{RxBytesDelta: 800, TxBytesDelta: 100, ObservedAt: now},
	}); err != nil {
		t.Fatal(err)
	}

	handler := NewRouter(Options{DB: store, AdminToken: "secret"})

	// Update nodeA with outbound 1000-byte quota and second-precision offset reset anchor.
	patchBody := `{"traffic_quota":{"quota_bytes":1000,"reset_at":"2026-01-01T00:00:00+08:00","billing_mode":"outbound","traffic_source":"nic"}}`
	req := httptest.NewRequest(http.MethodPatch, "/api/admin/nodes/"+nodeA.ID, bytes.NewBufferString(patchBody))
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH nodeA status=%d body=%s", rec.Code, rec.Body.String())
	}
	var updatedA adminNode
	if err := json.Unmarshal(rec.Body.Bytes(), &updatedA); err != nil {
		t.Fatal(err)
	}
	if updatedA.TrafficCycle == nil {
		t.Fatalf("expected traffic_cycle on PATCH response")
	}
	if updatedA.TrafficCycle.QuotaBytes != 1000 ||
		updatedA.TrafficCycle.ResetAt != "2026-01-01T00:00:00+08:00" ||
		updatedA.TrafficCycle.BillingMode != "outbound" ||
		updatedA.TrafficCycle.UsedBytes != 300 {
		t.Fatalf("unexpected nodeA traffic_cycle: %+v", updatedA.TrafficCycle)
	}

	// Update nodeB with max 1000-byte quota (80% used vs nodeA 30% used).
	patchBodyB := `{"traffic_quota":{"quota_bytes":1000,"reset_at":"2026-01-01T00:00:00Z","billing_mode":"max","traffic_source":"auto"}}`
	reqB := httptest.NewRequest(http.MethodPatch, "/api/admin/nodes/"+nodeB.ID, bytes.NewBufferString(patchBodyB))
	reqB.Header.Set("Authorization", "Bearer secret")
	recB := httptest.NewRecorder()
	handler.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusOK {
		t.Fatalf("PATCH nodeB status=%d body=%s", recB.Code, recB.Body.String())
	}

	// Verify sort=traffic&direction=desc returns nodeB (80%) before nodeA (30%).
	listReq := httptest.NewRequest(http.MethodGet, "/api/admin/nodes?limit=25&offset=0&sort=traffic&direction=desc", nil)
	listReq.Header.Set("Authorization", "Bearer secret")
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET nodes page status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var page adminNodesPage
	if err := json.Unmarshal(listRec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Nodes) != 2 || page.Nodes[0].ID != nodeB.ID || page.Nodes[1].ID != nodeA.ID {
		t.Fatalf("expected [nodeB, nodeA], got %+v", page.Nodes)
	}

	// Invalid reset_at must return 422.
	badReq := httptest.NewRequest(http.MethodPatch, "/api/admin/nodes/"+nodeA.ID, bytes.NewBufferString(`{"traffic_quota":{"quota_bytes":1000,"reset_at":"not-a-timestamp"}}`))
	badReq.Header.Set("Authorization", "Bearer secret")
	badRec := httptest.NewRecorder()
	handler.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for bad reset_at, got %d", badRec.Code)
	}
}
