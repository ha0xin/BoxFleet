package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/haoxin/boxfleet/internal/server/db"
)

func TestNodeMetricsIngestAndAdminEndpoints(t *testing.T) {
	ctx := context.Background()
	store := openAPITestDB(t)

	node, err := store.CreateNode(ctx, "probe-tokyo", "198.51.100.88")
	if err != nil {
		t.Fatal(err)
	}
	issued, err := store.IssueNodeToken(ctx, node.Name)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewRouter(Options{DB: store, AdminToken: "secret"})

	// 1. Heartbeat carries host_specs.
	hbBody := `{"agent_version":"v0.11.0","sing_box_version":"1.14.11","status":"ok","host_specs":{"cpu_model":"EPYC","cpu_cores":2,"mem_total_bytes":1073741824,"disk_total_bytes":10737418240,"platform":"debian 13","kernel_version":"6.12","arch":"amd64","virtualization":"kvm","tcp_congestion":"bbr"}}`
	hbReq := httptest.NewRequest(http.MethodPost, "/api/node/heartbeat", bytes.NewBufferString(hbBody))
	hbReq.Header.Set("Authorization", "Bearer "+issued.Token)
	hbReq.Header.Set("X-BoxFleet-Node", node.Name)
	hbRec := httptest.NewRecorder()
	handler.ServeHTTP(hbRec, hbReq)
	if hbRec.Code != http.StatusOK {
		t.Fatalf("heartbeat status=%d body=%s", hbRec.Code, hbRec.Body.String())
	}

	// 2. Metrics endpoint ingests live resource snapshot (server ignores spoofed node_name).
	now := time.Now().UTC().Format(time.RFC3339)
	mBody := `{"node_name":"spoofed","observed_at":"` + now + `","cpu_percent":24.5,"mem_used_bytes":536870912,"mem_total_bytes":1073741824,"disk_used_bytes":3221225472,"disk_total_bytes":10737418240,"load1":0.35,"load5":0.22,"load15":0.18,"uptime_seconds":172800,"net_rx_bytes_per_sec":2500000,"net_tx_bytes_per_sec":2400000,"tcp_connections":120,"udp_connections":14,"sing_box_rss_bytes":52428800,"sing_box_fds":180,"sing_box_fd_limit":65536}`
	mReq := httptest.NewRequest(http.MethodPost, "/api/node/metrics", bytes.NewBufferString(mBody))
	mReq.Header.Set("Authorization", "Bearer "+issued.Token)
	mReq.Header.Set("X-BoxFleet-Node", node.Name)
	mRec := httptest.NewRecorder()
	handler.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("metrics status=%d body=%s", mRec.Code, mRec.Body.String())
	}

	// 3. Admin node response exposes both host_specs and live_metrics.
	nodeReq := httptest.NewRequest(http.MethodGet, "/api/admin/nodes/"+node.ID, nil)
	nodeReq.Header.Set("Authorization", "Bearer secret")
	nodeRec := httptest.NewRecorder()
	handler.ServeHTTP(nodeRec, nodeReq)
	if nodeRec.Code != http.StatusOK {
		t.Fatalf("GET node status=%d body=%s", nodeRec.Code, nodeRec.Body.String())
	}
	var got adminNode
	if err := json.Unmarshal(nodeRec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.HostSpecs == nil || got.HostSpecs.TCPCongestion != "bbr" || got.HostSpecs.CPUCores != 2 {
		t.Fatalf("unexpected host_specs: %+v", got.HostSpecs)
	}
	if got.LiveMetrics == nil || got.LiveMetrics.CPUPercent != 24.5 || got.LiveMetrics.SingBoxFDs != 180 {
		t.Fatalf("unexpected live_metrics: %+v", got.LiveMetrics)
	}

	// 4. Admin node metrics series returns bucketed points.
	seriesReq := httptest.NewRequest(http.MethodGet, "/api/admin/nodes/"+node.ID+"/metrics?range=1h", nil)
	seriesReq.Header.Set("Authorization", "Bearer secret")
	seriesRec := httptest.NewRecorder()
	handler.ServeHTTP(seriesRec, seriesReq)
	if seriesRec.Code != http.StatusOK {
		t.Fatalf("GET metrics series status=%d body=%s", seriesRec.Code, seriesRec.Body.String())
	}
	var series db.NodeMetricsSeriesResult
	if err := json.Unmarshal(seriesRec.Body.Bytes(), &series); err != nil {
		t.Fatal(err)
	}
	if series.Range != "1h" || len(series.Points) != 1 || series.Points[0].CPUPercent != 24.5 {
		t.Fatalf("unexpected metrics series: %+v", series)
	}
}
