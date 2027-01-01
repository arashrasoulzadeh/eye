package main

import (
 "github.com/arashrasoulzadeh/eye/internal/sessionauth"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// Exercise actual server binaries in isolated container network namespaces.
// The database is the disposable service already provisioned by this CI job.
func TestPostgresServerReplicaFailover(t *testing.T) {
	container, binary := os.Getenv("EYE_TEST_POSTGRES_RESTART_CONTAINER"), os.Getenv("EYE_TEST_SERVER_BINARY")
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("EYE_TEST_MATERIALIZED_QUOTA") != "1" || container == "" || binary == "" {
		t.Skip("disposable CI replica fixture required")
	}
	if !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(container) {
		t.Fatal("expected exact service container ID")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 135*time.Second)
	defer cancel()
	runtime, _ := restartTestWorker(t, ctx)
	db := runtime.WithContext(ctx)
	var pending int64
	if err := db.Model(&model.PendingStreamEvent{}).Count(&pending).Error; err != nil || pending != 0 {
		t.Fatalf("replica test requires empty disposable queue: %d %v", pending, err)
	}

	docker := func(c context.Context, args ...string) (string, error) {
		out, err := exec.CommandContext(c, "docker", args...).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("docker %s: %w: %s", args[0], err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	networkJSON, err := docker(ctx, "inspect", "--format", "{{json .NetworkSettings.Networks}}", container)
	if err != nil {
		t.Fatal(err)
	}
	var networks map[string]struct{ IPAddress string }
	if err := json.Unmarshal([]byte(networkJSON), &networks); err != nil || len(networks) != 1 {
		t.Fatalf("expected one CI service network: %v", err)
	}
	var network, dbHost string
	for name, settings := range networks {
		network, dbHost = name, settings.IPAddress
	}
	if dbHost == "" {
		t.Fatal("service has no network address")
	}
	image, err := docker(ctx, "inspect", "--format", "{{.Config.Image}}", container)
	if err != nil {
		t.Fatal(err)
	}
	containerURL := func(key string) string {
		u, err := url.Parse(os.Getenv(key))
		if err != nil || u.Host == "" {
			t.Fatalf("invalid %s", key)
		}
		u.Host = dbHost + ":5432"
		return u.String()
	}
	runtimeURL, ingestURL := containerURL("RUNTIME_DATABASE_URL"), containerURL("INGEST_DATABASE_URL")
	suffix := uuid.NewString()
	admin, key, salt := "ci-admin-"+suffix, "ci-tenant-"+suffix, "ci-salt-"+suffix
	type replica struct{ name, http, grpc string }
	client := &http.Client{Timeout: 3*time.Second}
	defer client.CloseIdleConnections()

	drainFloor := os.Getenv("EYE_TEST_FAILOVER_DRAIN_MIN")
	switch drainFloor {
	case "": drainFloor = "50"
	case "50", "500":
	default: t.Fatal("expected failover drain floor 50 or 500")
	}
	adaptiveMax := os.Getenv("EYE_TEST_FAILOVER_ADAPTIVE_MAX")
	switch adaptiveMax {
	case "": adaptiveMax = "0"
	case "0", "1000":
	default: t.Fatal("expected failover adaptive cap 0 or 1000")
	}
	start := func(label string) replica {
		t.Helper()
		name := "eye-replica-"+suffix+"-"+label
		// Register cleanup before launching so even a partial start is removed.
		t.Cleanup(func() {
			c, stop := context.WithTimeout(context.Background(), 15*time.Second)
			defer stop()
			if t.Failed() {
				logs, _ := docker(c, "logs", "--tail", "80", name)
				t.Logf("%s logs:\n%s", label, logs)
			}
			_, _ = docker(c, "rm", "-f", name)
		})
		_, err := docker(ctx, "run", "-d", "--name", name, "--network", network,
			"-p", "127.0.0.1::8080", "-p", "127.0.0.1::50052",
			"--mount", "type=bind,source="+binary+",target=/eye-server,readonly",
			"--entrypoint", "/eye-server",
			// This disposable Docker fixture has no TLS certificates. Production
			// transport validation is covered separately in internal/config tests.
			"-e", "EYE_ENV=integration", "-e", "DB_DRIVER=postgres", "-e", "DB_MIGRATION_MODE=external",
			"-e", "ENABLE_POSTGRES_RLS=true", "-e", "MATERIALIZED_QUOTA_USAGE=true",
			"-e", "DATABASE_URL="+runtimeURL, "-e", "INGEST_DATABASE_URL="+ingestURL,
			"-e", "ADMIN_KEY="+admin, "-e", "API_KEY_SALT="+salt, "-e", "PORT=8080",
			"-e", "SNAPSHOT_DIR=/tmp/eye-snapshots", "-e", "MODEL_REGISTRY_DIR=/tmp/eye-models",
			"-e", "INGEST_DRAIN_MIN_EVENTS="+drainFloor, "-e", "INGEST_DRAIN_ADAPTIVE_MAX_EVENTS="+adaptiveMax, image)
		if err != nil {
			t.Fatal(err)
		}
		h, err := docker(ctx, "port", name, "8080/tcp")
		if err != nil {
			t.Fatal(err)
		}
		g, err := docker(ctx, "port", name, "50052/tcp")
		if err != nil {
			t.Fatal(err)
		}
		return replica{name, "http://"+h, g}
	}
	wait := func(what string, check func() bool) {
		t.Helper()
		deadline := time.NewTimer(25*time.Second)
		defer deadline.Stop()
		for {
			if check() {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatalf("%s: %v", what, ctx.Err())
			case <-deadline.C:
				t.Fatalf("timed out: %s", what)
			case <-time.After(200*time.Millisecond):
			}
		}
	}
	ready := func(r replica) bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.http+"/readyz", nil)
		if err != nil {
			return false
		}
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		return res.StatusCode == http.StatusOK
	}
	grpcReady := func(r replica) bool {
		conn, err := grpc.NewClient(r.grpc, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return false
		}
		defer conn.Close()
		c, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		res, err := healthpb.NewHealthClient(conn).Check(c, &healthpb.HealthCheckRequest{Service: "eye.v1.Collector"})
		return err == nil && res.GetStatus() == healthpb.HealthCheckResponse_SERVING
	}
	request := func(r replica, method, path, header, token string, body any, dst any) {
		t.Helper()
		var encoded []byte
		if body != nil {
			var err error
			encoded, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, r.http+path, bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(header, token)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if err != nil || res.StatusCode < 200 || res.StatusCode >= 300 {
			t.Fatalf("%s %s: status=%d err=%v body=%s", method, path, res.StatusCode, err, raw)
		}
		if dst != nil {
			if err := json.Unmarshal(raw, dst); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}
	}

	a, b := start("a"), start("b")
	wait("both HTTP replicas ready", func() bool { return ready(a) && ready(b) })
	wait("both gRPC health services serving", func() bool { return grpcReady(a) && grpcReady(b) })
	// Exercise a real load balancer, not a client that manually chooses a
	// surviving replica. Both listeners use HTTP readiness health checks;
	// gRPC is passed through over TCP. Disable proxy retries so an ambiguous
	// POST is never silently replayed by the balancer.
	proxyName := "eye-lb-" + suffix
	proxyConfig := filepath.Join(t.TempDir(), "haproxy.cfg")
	config := fmt.Sprintf(`global
    maxconn 64
defaults
    timeout connect 1s
    timeout client 10s
    timeout server 10s
    timeout check 1s
    retries 0
resolvers docker_dns
    nameserver docker 127.0.0.11:53
    hold valid 1s
    hold nx 1s
    hold other 1s
    hold refused 1s
    hold timeout 1s
frontend api
    mode http
    bind :8080
    default_backend api_nodes
backend api_nodes
    mode http
    balance roundrobin
    option httpchk GET /readyz
    http-check expect status 200
    http-response set-header X-Eye-Test-Replica %%[srv_name]
    server a %s:8080 check inter 200ms fall 1 rise 1 resolvers docker_dns init-addr last,libc,none
    server b %s:8080 check inter 200ms fall 1 rise 1 resolvers docker_dns init-addr last,libc,none
frontend query
    mode tcp
    bind :50052
    default_backend query_nodes
backend query_nodes
    mode tcp
    balance roundrobin
    option httpchk GET /readyz
    http-check expect status 200
    server a %s:50052 check port 8080 inter 200ms fall 1 rise 1 resolvers docker_dns init-addr last,libc,none
    server b %s:50052 check port 8080 inter 200ms fall 1 rise 1 resolvers docker_dns init-addr last,libc,none
`, a.name, b.name, a.name, b.name)
	if err := os.WriteFile(proxyConfig, []byte(config), 0644); err != nil {
		t.Fatal(err)
	}
	startProxy := func(name string) replica {
		t.Helper()
		t.Cleanup(func() {
			c, stop := context.WithTimeout(context.Background(), 15*time.Second)
			defer stop()
			if t.Failed() {
				logs, _ := docker(c, "logs", "--tail", "80", name)
				t.Logf("load balancer %s logs: %s", name, logs)
			}
			_, _ = docker(c, "rm", "-f", name)
		})
		if _, err := docker(ctx, "run", "-d", "--name", name, "--network", network,
			"-p", "127.0.0.1::8080", "-p", "127.0.0.1::50052",
			"--mount", "type=bind,source="+proxyConfig+",target=/usr/local/etc/haproxy/haproxy.cfg,readonly",
			"--entrypoint", "haproxy", "haproxy:3.0-alpine", "-db", "-f", "/usr/local/etc/haproxy/haproxy.cfg"); err != nil {
			t.Fatal(err)
		}
		h, err := docker(ctx, "port", name, "8080/tcp")
		if err != nil { t.Fatal(err) }
		g, err := docker(ctx, "port", name, "50052/tcp")
		if err != nil { t.Fatal(err) }
		return replica{name, "http://" + h, g}
	}
	lb := startProxy(proxyName)
	probe := func() (int, string) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, lb.http+"/readyz", nil)
		if err != nil { t.Fatal(err) }
		req.Close = true
		res, err := client.Do(req)
		if err != nil { return 0, "" }
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode, res.Header.Get("X-Eye-Test-Replica")
	}
	seen := map[string]bool{}
	wait("load balancer routes to both ready replicas", func() bool {
		status, backend := probe()
		if status == http.StatusOK { seen[backend] = true }
		return seen["a"] && seen["b"]
	})
	wait("gRPC available through load balancer", func() bool { return grpcReady(lb) })
	var tenant, session struct{ ID string }
	request(lb, "POST", "/tenants", "x-admin-key", admin, map[string]string{"Name": suffix, "APIKey": key}, &tenant)
	if tenant.ID == "" {
		t.Fatal("tenant creation failed")
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		clean := runtime.WithContext(c)
		for _, table := range []any{&model.PendingStreamEvent{}, &model.IngestReceipt{}} {
			if err := clean.Where("event_id LIKE ?", suffix+"-%").Delete(table).Error; err != nil {
				t.Error(err)
			}
		}
		for _, table := range []any{&model.Event{}, &model.EventBucket{}, &model.AggregateCount{}, &model.Session{}} {
			if err := clean.Where("tenant_id = ?", tenant.ID).Delete(table).Error; err != nil {
				t.Error(err)
			}
		}
		if err := clean.Where("id = ?", tenant.ID).Delete(&model.Tenant{}).Error; err != nil {
			t.Error(err)
		}
	}()
	request(lb, "PUT", "/tenants/"+tenant.ID+"/quota", "x-admin-key", admin, map[string]int{"event_limit": 10, "storage_limit": 10000}, nil)
	request(lb, "POST", "/sessions", "x-api-key", key, map[string]string{"tenant_id": tenant.ID}, &session)
	if session.ID == "" {
		t.Fatal("session creation failed")
	}
	canonicalSessionID,ok:=sessionauth.Canonical(session.ID);if !ok{t.Fatal("expected session capability")}
 now := time.Now().UnixMilli()
	event := func(i int) map[string]any {
		return map[string]any{"event_id": fmt.Sprintf("%s-%d", suffix, i), "session_id": session.ID, "event_name": "replica_failover", "client_ts": now+int64(i), "dims": map[string]any{}, "payload": map[string]any{}}
	}
	send := func(r replica, route string, i, accepted int) {
		t.Helper()
		var counts struct{ Accepted, Rejected int }
		request(r, "POST", route, "x-api-key", key, map[string]any{"events": []any{event(i)}}, &counts)
		if counts.Accepted != accepted || counts.Rejected != 1-accepted {
			t.Fatalf("event %d on %s: %+v want accepted=%d", i, route, counts, accepted)
		}
	}
	queryStream := func(r replica, want []int, after *eyev1.Event) *eyev1.Event {
		t.Helper()
		conn, err := grpc.NewClient(r.grpc, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		c, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		c = metadata.AppendToOutgoingContext(c,"x-admin-key",admin)
		if after != nil {
			c = metadata.AppendToOutgoingContext(c, service.QueryResumeTimestampKey, strconv.FormatInt(after.GetClientTs(), 10), service.QueryResumeEventIDKey, after.GetEventId())
		}
		stream, err := eyev1.NewCollectorClient(conn).QueryStream(c, &eyev1.QueryStreamRequest{
			TenantId: tenant.ID, SessionId: canonicalSessionID, EventName: "replica_failover", PageSize: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if after != nil {
			header, err := stream.Header()
			ack := header.Get(service.QueryResumeAckKey)
			if err != nil || len(ack) != 1 || ack[0] != service.QueryResumeVersion {
				t.Fatalf("resume acknowledgement: %v %v", header, err)
			}
		}
		var last *eyev1.Event
		expected := make(map[string]bool, len(want))
		for _, i := range want {
			expected[fmt.Sprintf("%s-%d", suffix, i)] = true
		}
		pages := 0
		for {
			page, err := stream.Recv()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("query stream %s: %v", r.name, err)
			}
			pages++
			if len(page.GetEvents()) != 1 {
				t.Fatalf("expected one event per page, got %d", len(page.GetEvents()))
			}
			for _, e := range page.GetEvents() {
				if !expected[e.GetEventId()] || e.GetSessionId() != canonicalSessionID || e.GetEventName() != "replica_failover" {
					t.Fatalf("unexpected or duplicate streamed event: %s", e.GetEventId())
				}
				delete(expected, e.GetEventId())
				last = e
			}
		}
		if len(expected) != 0 || pages != len(want) {
			t.Fatalf("stream %s: missing=%v pages=%d want=%d", r.name, expected, pages, len(want))
		}
		return last
	}

	// Exercise the real credential bootstrap and restricted ingestion pool
	// through HAProxy, before and after a replica is killed. Query only
	// identities from the original authenticated session.
	lookupReceipts := func(r replica, wanted, expected []int) {
		t.Helper()
		items := make([]map[string]string, 0, len(wanted))
		for _, i := range wanted {
			items = append(items, map[string]string{"session_id": session.ID, "event_id": fmt.Sprintf("%s-%d", suffix, i)})
		}
		var result struct { AdmittedEventIDs []string `json:"admitted_event_ids"` }
		request(r, "POST", "/ingest/receipts", "x-api-key", key, map[string]any{"events":items}, &result)
		if result.AdmittedEventIDs == nil || len(result.AdmittedEventIDs) != len(expected) {
			t.Fatalf("receipt lookup %s: got %v want %v", r.name, result.AdmittedEventIDs, expected)
		}
		for j, i := range expected {
			if result.AdmittedEventIDs[j] != fmt.Sprintf("%s-%d", suffix, i) {
				t.Fatalf("receipt lookup order: %v", result.AdmittedEventIDs)
			}
		}
	}
	// Use a single bounded SSE connection for each assertion. This runs
	// only in the dedicated redundant-proxy profile, not capacity profiles.
	testLive := os.Getenv("EYE_TEST_REDUNDANT_PROXY") == "1"
	type liveFrame struct {
		id, kind, reason string
		events []model.Event
		count, sessionCount *int64
	}
	liveClient := &http.Client{Timeout: 12*time.Second}
	defer liveClient.CloseIdleConnections()
	liveScope := "tenant_id="+url.QueryEscape(tenant.ID)+"&session_id="+url.QueryEscape(canonicalSessionID)
	livePath := "/live-events?mode=durable&"+liveScope
	openLive := func(r replica,path,mode,cursor string)(*http.Response,*bufio.Scanner) {
		t.Helper()
		req,err:=http.NewRequestWithContext(ctx,http.MethodGet,r.http+path,nil)
		if err!=nil { t.Fatal(err) }
		req.Header.Set("x-admin-key",admin)
		if cursor!="" { req.Header.Set("Last-Event-ID",cursor) }
		res,err:=liveClient.Do(req)
		if err!=nil { t.Fatalf("live %s: %v",r.name,err) }
		if res.StatusCode!=http.StatusOK || res.Header.Get("X-Eye-Live-Mode")!=mode ||
			(mode=="durable-events-v1" && res.Header.Get("X-Eye-Live-Checkpoint-Version")!="2") {
			res.Body.Close()
			t.Fatalf("live %s: status=%d mode=%s checkpoint=%s",r.name,res.StatusCode,res.Header.Get("X-Eye-Live-Mode"),res.Header.Get("X-Eye-Live-Checkpoint-Version"))
		}
		t.Cleanup(func(){ _=res.Body.Close() })
		scanner:=bufio.NewScanner(res.Body)
		scanner.Buffer(make([]byte,4096),1<<20)
		return res,scanner
	}
	nextLive := func(scanner *bufio.Scanner) liveFrame {
		t.Helper()
		var frame liveFrame
		for scanner.Scan() {
			line:=scanner.Text()
			if value,ok:=strings.CutPrefix(line,"id: ");ok { frame.id=value }
			if value,ok:=strings.CutPrefix(line,"event: ");ok { frame.kind=value }
			if value,ok:=strings.CutPrefix(line,"data: ");ok {
				var payload struct {
					Events []model.Event `json:"events"`
					Reason string `json:"reason"`
					Count *int64 `json:"count"`
					SessionCount *int64 `json:"event_count"`
				}
				if err:=json.Unmarshal([]byte(value),&payload);err!=nil { t.Fatal(err) }
				frame.events,frame.reason,frame.count,frame.sessionCount=payload.Events,payload.Reason,payload.Count,payload.SessionCount
				return frame
			}
		}
		t.Fatalf("SSE ended before expected frame: %v",scanner.Err())
		return frame
	}
	readReplay := func(r replica,cursor string,wanted []int) string {
		t.Helper()
		res,scanner:=openLive(r,livePath,"durable-events-v1",cursor)
		defer res.Body.Close()
		var persisted []model.Event
		if err:=db.Where("tenant_id = ? AND session_id = ? AND event_id IN ?",tenant.ID,canonicalSessionID,func() []string {
			ids:=make([]string,0,len(wanted))
			for _,i:=range wanted { ids=append(ids,fmt.Sprintf("%s-%d",suffix,i)) }
			return ids
		}()).Order("live_sequence ASC").Find(&persisted).Error;err!=nil { t.Fatal(err) }
		if len(persisted)!=len(wanted) { t.Fatalf("persisted replay rows=%d want=%d",len(persisted),len(wanted)) }
		read:=0
		for read<len(persisted) {
			frame:=nextLive(scanner)
			if frame.kind!="" || frame.id=="" || len(frame.events)==0 || frame.id==cursor { t.Fatalf("invalid replay page: %+v",frame) }
			for _,row:=range frame.events {
				if read>=len(persisted) || row.TenantID!=tenant.ID || row.SessionID!=canonicalSessionID || row.EventID!=persisted[read].EventID || persisted[read].LiveSequence<=0 ||
					(read>0 && persisted[read].LiveSequence!=persisted[read-1].LiveSequence+1) {
					t.Fatalf("unexpected replay event %s at position %d",row.EventID,read)
				}
				read++
			}
			cursor=frame.id
		}
		return cursor
	}
	assertSnapshots:=func(r replica,want int64) {
		t.Helper()
		for _,test:=range []struct{path,mode string; session bool}{
			{"/live-session?"+liveScope,"snapshot-v1",true},
			{"/live-counters?mode=committed&tenant_id="+url.QueryEscape(tenant.ID),"committed-count-v1",false},
		}{
			res,scanner:=openLive(r,test.path,test.mode,"")
			frame:=nextLive(scanner)
			res.Body.Close()
			got:=frame.count
			if test.session { got=frame.sessionCount }
			if got==nil || *got!=want { t.Fatalf("live snapshot %s %s: %+v want=%d",r.name,test.mode,frame,want) }
		}
		conn,err:=grpc.NewClient(r.grpc,grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err!=nil { t.Fatal(err) }
		defer conn.Close()
		countCtx,stop:=context.WithTimeout(metadata.AppendToOutgoingContext(ctx,
			"x-admin-key",admin,service.LiveCounterModeKey,service.LiveCounterCommittedMode),5*time.Second)
		defer stop()
		stream,err:=eyev1.NewCollectorClient(conn).LiveCounters(countCtx,&eyev1.LiveCountersRequest{TenantId:tenant.ID})
		if err!=nil { t.Fatal(err) }
		header,err:=stream.Header()
		ack:=header.Get(service.LiveCounterAckKey)
		if err!=nil || len(ack)!=1 || ack[0]!=service.LiveCounterCommittedAck { t.Fatalf("committed gRPC counter acknowledgement: %v %v",header,err) }
		response,err:=stream.Recv()
		if err!=nil || response.GetCount()!=want { t.Fatalf("committed gRPC count on %s: %v %v want=%d",r.name,response,err,want) }
	}
	var liveCheckpoint string
	if testLive {
		// The production binary must enforce the same admin-only read
		// boundary as REST, not the public ingestion-key policy.
		conn,err:=grpc.NewClient(a.grpc,grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err!=nil { t.Fatal(err) }
		defer conn.Close()
		for _,pairs:=range [][]string{nil,{"x-api-key",key},{"x-admin-key","invalid"}} {
			unauth,stop:=context.WithTimeout(metadata.AppendToOutgoingContext(ctx,pairs...),3*time.Second)
			collector:=eyev1.NewCollectorClient(conn)
			stream,err:=collector.QueryStream(unauth,&eyev1.QueryStreamRequest{TenantId:tenant.ID})
			if err==nil { _,err=stream.Recv() }
			if grpcstatus.Code(err)!=codes.Unauthenticated { stop();t.Fatalf("unauthorized gRPC query: %v",err) }
			counter,err:=collector.LiveCounters(unauth,&eyev1.LiveCountersRequest{TenantId:tenant.ID})
			if err==nil { _,err=counter.Recv() }
			stop()
			if grpcstatus.Code(err)!=codes.Unauthenticated { t.Fatalf("unauthorized gRPC counter: %v",err) }
		}
		res,scanner:=openLive(a,livePath,"durable-events-v1","")
		frame:=nextLive(scanner)
		res.Body.Close()
		if frame.id=="" || frame.kind!="" || len(frame.events)!=0 { t.Fatalf("initial live baseline: %+v",frame) }
		liveCheckpoint=frame.id
		assertSnapshots(b,0)
	}

	lookupReceipts(lb, []int{0,3}, nil)
	send(a, "/ingest", 0, 1)
	wait("first event visible before failover", func() bool {
		var n int64
		if err := db.Model(&model.Event{}).Where("tenant_id = ?", tenant.ID).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n == 1
	})
	checkpoint := queryStream(lb, []int{0}, nil)
	// Admit another event immediately before the crash; the surviving
	// replica must recover it whether or not its drain has committed.
	// Admit through the aggregate-producing route before the crash.
	send(a, "/ingest/stream", 3, 1)
	lookupReceipts(b, []int{3,2,0}, []int{3,0})
	// Abruptly kill the actual API server after a successful admission.
	if _, err := docker(ctx, "kill", "--signal", "KILL", a.name); err != nil {
		t.Fatal(err)
	}
	wait("failed replica unavailable", func() bool { return !ready(a) && !grpcReady(a) })
	wait("surviving replica available", func() bool { return ready(b) && grpcReady(b) })
	// Keep the original load-balancer endpoint after the crash. Wait for
	// the active health check to remove a; prove repeated routing to b.
	consecutive := 0
	wait("load balancer excludes failed replica", func() bool {
		status, backend := probe()
		if status == http.StatusOK && backend == "b" { consecutive++ } else { consecutive = 0 }
		return consecutive >= 5
	})
	wait("gRPC survives through unchanged endpoint", func() bool { return grpcReady(lb) })
	lookupReceipts(lb, []int{3,1,0}, []int{3,0})
	send(lb, "/ingest/stream", 0, 0)
	// Changing routes on retry must not change the original aggregate decision.
	send(lb, "/ingest", 3, 0)
	send(lb, "/ingest/stream", 1, 1)
	lookupReceipts(lb, []int{1,2,0,3}, []int{1,0,3})
	count := func(table any) int64 {
		var n int64
		if err := db.Model(table).Where("tenant_id = ?", tenant.ID).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	wait("three persisted events", func() bool { return count(&model.Event{}) == 3 })
	queryStream(b, []int{0, 1, 3}, nil)
	queryStream(lb, []int{1, 3}, checkpoint)
	c := start("replacement")
	wait("replacement ready", func() bool { return ready(c) && grpcReady(c) })
	send(c, "/ingest", 1, 0)
	send(c, "/ingest", 2, 1)
	wait("four persisted events", func() bool { return count(&model.Event{}) == 4 })
	send(b, "/ingest/stream", 2, 0)
	if count(&model.IngestReceipt{}) != 4 {
		t.Fatal("unexpected receipt count")
	}
	var queued int64
	if err := db.Model(&model.PendingStreamEvent{}).Where("event_id LIKE ?", suffix+"-%").Count(&queued).Error; err != nil || queued != 0 {
		t.Fatalf("pending: %d %v", queued, err)
	}
	var persisted model.Session
	if err := db.First(&persisted, "id = ?", canonicalSessionID).Error; err != nil || persisted.EventCount != 4 {
		t.Fatalf("session count: %d %v", persisted.EventCount, err)
	}
	for _, table := range []any{&model.AggregateCount{}, &model.EventBucket{}} {
		q := db.Model(table).Where("tenant_id = ?", tenant.ID)
		// Only events 1 and 3 were originally admitted through /ingest/stream.
		// /ingest intentionally skips AggregateCount, but both routes maintain buckets.
		want := int64(2)
		if _, ok := table.(*model.EventBucket); ok {
			q = q.Where("bucket = ?", "minute")
			want = 4
		}
		var n int64
		if err := q.Select("COALESCE(SUM(count),0)").Scan(&n).Error; err != nil || n != want {
			t.Fatalf("%T total: got %d want %d: %v", table, n, want, err)
		}
	}
	var usage int64
	if err := db.Raw("SELECT COALESCE(SUM(event_count),0) FROM public.eye_monthly_event_usage WHERE tenant_id = ?", tenant.ID).Scan(&usage).Error; err != nil || usage != 4 {
		t.Fatalf("materialized usage: %d %v", usage, err)
	}
	for _, r := range []replica{b, c, lb} {
		var result []json.RawMessage
		request(r, "GET", "/query?tenant_id="+url.QueryEscape(tenant.ID), "x-admin-key", admin, nil, &result)
		queryStream(r, []int{0, 1, 2, 3}, nil)
		queryStream(r, []int{1, 2, 3}, checkpoint)
		if len(result) != 4 {
			t.Fatalf("%s query returned %d events", r.name, len(result))
		}
	}
	// Run separately from the historical capacity profiles. The fixture
	// exposes two independent proxy endpoints; the caller reconnects explicitly,
	// without claiming an existing TCP connection can migrate.
	if testLive {
		// The checkpoint was captured on the now-dead replica a.
		liveCheckpoint=readReplay(b,liveCheckpoint,[]int{0,1,2,3})
		assertSnapshots(b,4)
		assertSnapshots(c,4)
		secondary := startProxy(proxyName+"-secondary")
		wait("secondary proxy ready", func() bool { return ready(secondary) && grpcReady(secondary) })
		// Establish a long-lived gRPC health stream through the active proxy.
		conn, err := grpc.NewClient(lb.grpc, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil { t.Fatal(err) }
		defer conn.Close()
		watchCtx, stopWatch := context.WithTimeout(ctx, 15*time.Second)
		defer stopWatch()
		stream, err := healthpb.NewHealthClient(conn).Watch(watchCtx, &healthpb.HealthCheckRequest{Service:"eye.v1.Collector"})
		if err != nil { t.Fatal(err) }
		if state, err := stream.Recv(); err != nil || state.GetStatus() != healthpb.HealthCheckResponse_SERVING {
			t.Fatalf("active proxy health stream not established: %v %v", state, err)
		}
		activeLive,activeScanner:=openLive(lb,livePath,"durable-events-v1",liveCheckpoint)
		defer activeLive.Body.Close()
		if frame:=nextLive(activeScanner);frame.id!=liveCheckpoint || frame.kind!="" || len(frame.events)!=0 { t.Fatalf("active proxy checkpoint: %+v",frame) }
		started := time.Now()
		if _, err := docker(ctx, "kill", "--signal", "KILL", lb.name); err != nil { t.Fatal(err) }
		if _, err := stream.Recv(); err == nil || watchCtx.Err() != nil {
			t.Fatalf("existing stream did not terminate on proxy loss: %v", err)
		}
		// EOF or a transport error is expected, but not a deadline.
		// No SSE connection can migrate to the secondary transparently.
		for activeScanner.Scan() {}
		if err:=activeScanner.Err();err!=nil && (strings.Contains(err.Error(),"deadline") || strings.Contains(err.Error(),"Timeout")) { t.Fatalf("active SSE did not terminate on proxy loss: %v",err) }
		activeLive.Body.Close()
		wait("active proxy unavailable", func() bool { return !ready(lb) && !grpcReady(lb) })
		wait("advertised secondary serves new connections", func() bool { return ready(secondary) && grpcReady(secondary) })
		recovery := time.Since(started)
		// Reconcile prior admissions before replaying the original IDs.
		lookupReceipts(secondary, []int{3,2,1,0,4}, []int{3,2,1,0})
		send(secondary, "/ingest/stream", 3, 0)
		send(secondary, "/ingest/stream", 4, 1)
		wait("new event materialized via secondary", func() bool { return count(&model.Event{}) == 5 })
		queryStream(secondary, []int{1,2,3,4}, checkpoint)
		liveCheckpoint=readReplay(secondary,liveCheckpoint,[]int{4})
		assertSnapshots(secondary,5)
		// Replace the original backend under its advertised DNS name.
		oldID, err := docker(ctx,"inspect","--format","{{.Id}}",a.name)
		if err != nil { t.Fatal(err) }
		if _, err := docker(ctx,"rm",a.name); err != nil { t.Fatal(err) }
		replacement := start("a")
		newID, err := docker(ctx,"inspect","--format","{{.Id}}",replacement.name)
		if err != nil || newID == oldID { t.Fatal("backend was not replaced") }
		wait("replacement ready", func() bool { return ready(replacement) && grpcReady(replacement) })
		lb = secondary
		seen = map[string]bool{}
		wait("secondary discovers replacement under original DNS name", func() bool {
			status, backend := probe()
			if status == http.StatusOK { seen[backend] = true }
			return seen["a"] && seen["b"]
		})
		lookupReceipts(secondary, []int{0,1,2,3,4}, []int{0,1,2,3,4})
		send(secondary, "/ingest", 4, 0)
		if count(&model.Event{}) != 5 || count(&model.IngestReceipt{}) != 5 { t.Fatal("duplicate or missing data after proxy loss") }
		if err := db.First(&persisted,"id = ?",canonicalSessionID).Error; err != nil || persisted.EventCount != 5 { t.Fatalf("session count: %d %v", persisted.EventCount,err) }
		for _, table := range []any{&model.AggregateCount{},&model.EventBucket{}} {
			q := db.Model(table).Where("tenant_id = ?",tenant.ID)
			want := int64(3)
			if _,ok:=table.(*model.EventBucket);ok { q=q.Where("bucket = ?","minute");want=5 }
			var n int64
			if err:=q.Select("COALESCE(SUM(count),0)").Scan(&n).Error;err!=nil||n!=want{t.Fatalf("%T total=%d want=%d: %v",table,n,want,err)}
		}
		var totals struct{EventCount,StorageBytes int64}
		if err:=db.Raw("SELECT COALESCE(SUM(event_count),0) AS event_count, COALESCE(SUM(storage_bytes),0) AS storage_bytes FROM public.eye_monthly_event_usage WHERE tenant_id = ?",tenant.ID).Scan(&totals).Error;err!=nil||totals.EventCount!=5||totals.StorageBytes!=20{t.Fatalf("quota totals %+v: %v",totals,err)}
		// Commit actual compliance erasure on one replica and verify
		// the disconnected checkpoint and both snapshot types on another.
		var erased struct { EventsDeleted int64 `json:"events_deleted"` }
		request(b,"DELETE","/compliance/erase","x-admin-key",admin,map[string]string{"session_id":canonicalSessionID},&erased)
		if erased.EventsDeleted!=5 { t.Fatalf("erased events=%d want=5",erased.EventsDeleted) }
		erasedStream,erasedScanner:=openLive(replacement,livePath,"durable-events-v1",liveCheckpoint)
		if frame:=nextLive(erasedScanner);frame.kind!="reset-required" || frame.reason!="session_unavailable" || len(frame.events)!=0 { t.Fatalf("erased resume: %+v",frame) }
		erasedStream.Body.Close()
		assertSnapshots(replacement,0)
		if count(&model.Event{})!=0 || count(&model.IngestReceipt{})!=0 || count(&model.Session{})!=0 { t.Fatal("session erasure left raw data or receipt identities") }
		t.Log("LIVE_DURABLE_FAILOVER cross_replica_replay=true proxy_reconnect=true sequence_order=true committed_snapshots=true grpc_committed_counts=true erasure_reset=true")
		t.Logf("REDUNDANT_PROXY_FAILOVER terminated_stream=true explicit_reconnect=true replacement_discovered=true persisted=5 receipts=5 elapsed_ms=%d",recovery.Milliseconds())
		return
	}

	// With a already dead, stop the remaining configured backend and
	// require a fail-closed 503 rather than routing to an unhealthy server.
	// c is deliberately not registered: replacement discovery is outside
	// this static two-backend fixture.
	if _, err := docker(ctx, "stop", "--time", "1", b.name); err != nil { t.Fatal(err) }
	wait("no ready backend returns 503", func() bool {
		status, backend := probe()
		return status == http.StatusServiceUnavailable && backend == ""
	})
	if _, err := docker(ctx, "start", b.name); err != nil { t.Fatal(err) }
	// Docker may allocate different published host ports on restart.
	// HAProxy resolves the container name internally, but direct metrics
	// scrapes must use the current host mapping, not the pre-restart port.
	bHTTP, err := docker(ctx, "port", b.name, "8080/tcp")
	if err != nil { t.Fatal(err) }
	bGRPC, err := docker(ctx, "port", b.name, "50052/tcp")
	if err != nil { t.Fatal(err) }
	b.http, b.grpc = "http://" + bHTTP, bGRPC
	wait("restarted backend directly ready", func() bool { return ready(b) && grpcReady(b) })
	wait("original backend rejoins load balancer", func() bool {
		status, backend := probe()
		return status == http.StatusOK && backend == "b"
	})
	wait("gRPC available after backend rejoins", func() bool { return grpcReady(lb) })
	send(lb, "/ingest/stream", 2, 0)
	lookupReceipts(lb, []int{3,2,1,0}, []int{3,2,1,0})
	queryStream(lb, []int{1, 2, 3}, checkpoint)
	if count(&model.Event{}) != 4 || count(&model.IngestReceipt{}) != 4 {
		t.Fatal("unexpected persisted count after load balancer recovery")
	}
	t.Log("INGEST_REPLICA_FAILOVER killed=1 surviving=1 replacement=1 persisted=4 receipts=4 aggregate_count=2 bucket_count=4 pending=0 grpc_query_stream=true grpc_resume=true load_balancer=true all_backends_down_503=true rejoined=true receipt_lookup=true")

	// Keep the low-volume checks above intact. Restore both configured
	// backends and exercise a separate bounded concurrent workload.
	if _, err := docker(ctx, "start", a.name); err != nil {
		t.Fatal(err)
	}
	seen = map[string]bool{}
	wait("both load-test backends ready", func() bool {
		status, backend := probe()
		if status == http.StatusOK { seen[backend] = true }
		return seen["a"] && seen["b"]
	})
	// Keep only the two configured workers during the load measurement.
	// The replacement from the low-volume test must not drain invisibly.
	if _, err := docker(ctx, "stop", "--time", "1", c.name); err != nil { t.Fatal(err) }
	const producers, batchSize = 4, 10
	rounds := 20
	switch os.Getenv("EYE_TEST_FAILOVER_ROUNDS") {
	case "", "20":
	case "100": rounds = 100
	default: t.Fatal("expected failover rounds 20 or 100")
	}
	interval := 250 * time.Millisecond
	switch os.Getenv("EYE_TEST_FAILOVER_INTERVAL_MS") {
	case "", "250":
	case "125": interval = 125 * time.Millisecond
	case "100": interval = 100 * time.Millisecond
	default: t.Fatal("expected failover interval 100, 125 or 250 ms")
	}
	offered := float64(producers*batchSize) / interval.Seconds()
	retryMode := os.Getenv("EYE_TEST_FAILOVER_RETRY_MODE")
	switch retryMode {
	case "": retryMode = "full_db"
	case "full_db", "full_http", "selective_http":
	default: t.Fatal("expected failover retry mode full_db, full_http or selective_http")
	}
	// The default free tier permits only five events/s per replica. Use the
	// existing enterprise tier (500/s) for the disposable load tenant so
	// admission throttling does not dominate the recovery experiment.
	request(lb, "PUT", "/tenants/"+tenant.ID+"/tier", "x-admin-key", admin,
		map[string]string{"tier": "enterprise"}, nil)
	var loadTenant model.Tenant
	if err := db.First(&loadTenant, "id = ?", tenant.ID).Error; err != nil || loadTenant.Tier != "enterprise" {
		t.Fatalf("load tenant tier: %s %v", loadTenant.Tier, err)
	}
	loadEvents := producers * rounds * batchSize
	finalEvents := 4 + loadEvents
	request(lb, "PUT", "/tenants/"+tenant.ID+"/quota", "x-admin-key", admin,
		map[string]int{"event_limit": finalEvents+10, "storage_limit": 4*(finalEvents+10)}, nil)
	loadCtx, stopLoad := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { stopLoad(); workers.Wait() }()
	firstDone := make(chan struct{}, producers)
	crashRound := make(chan struct{}, producers)
	beginCrash := make(chan struct{})
	crashComplete := make(chan struct{})
	results := make(chan error, producers)
	var retryMu sync.Mutex
	retryCount := 0
	var batchLatencies []time.Duration
	var transientResponses int
	var transportFailures int
	var partialResponses, zeroAcceptedResponses, reportedRejections int
	var ingestRequests, ingestEventAttempts, knownAdmittedAttempts, ingestBodyBytes int64
	var receiptRequests, receiptTransientFailures, receiptBodyBytes, receiptResponseBytes int64
	// The historical full_db profile uses the integration database as an
	// oracle. Both new HTTP profiles use the tenant-facing receipt API.
	// Never infer identities from aggregate accepted/rejected counts.
	// Selective retries keep every original ID and event body unchanged.
	// All counters describe application attempts, not TCP wire bytes.
	postBatch := func(worker, round int) error {
		events := make([]map[string]any, 0, batchSize)
		ids := make([]string, 0, batchSize)
		for j := 0; j < batchSize; j++ {
			i := 4 + (worker*rounds+round)*batchSize+j
			e := event(i)
			events = append(events, e)
			ids = append(ids, e["event_id"].(string))
		}
		known := make(map[string]bool, batchSize)
		requested := make(map[string]bool, batchSize)
		items := make([]map[string]string, 0, batchSize)
		for _, id := range ids {
			requested[id] = true
			items = append(items, map[string]string{"session_id": session.ID, "event_id": id})
		}
		lookupBody, err := json.Marshal(map[string]any{"events":items})
		if err != nil { return err }
		deadline, cancel := context.WithTimeout(loadCtx, 15*time.Second)
		defer cancel()
		for attempt := 0; ; attempt++ {
			if attempt > 0 {
				retryMu.Lock()
				retryCount++
				retryMu.Unlock()
			}
			sendEvents := make([]map[string]any, 0, batchSize)
			alreadyKnown := 0
			for i, e := range events {
				if known[ids[i]] && retryMode == "selective_http" { continue }
				if known[ids[i]] { alreadyKnown++ }
				sendEvents = append(sendEvents,e)
			}
			if len(sendEvents) == 0 { return nil }
			body, err := json.Marshal(map[string]any{"events":sendEvents})
			if err != nil { return err }
			req, err := http.NewRequestWithContext(deadline, http.MethodPost, lb.http+"/ingest/stream", bytes.NewReader(body))
			if err != nil { return err }
			req.Header.Set("x-api-key", key)
			req.Header.Set("Content-Type", "application/json")
			retryMu.Lock()
			ingestRequests++
			ingestEventAttempts += int64(len(sendEvents))
			knownAdmittedAttempts += int64(alreadyKnown)
			ingestBodyBytes += int64(len(body))
			retryMu.Unlock()
			res, err := client.Do(req)
			if err != nil {
				retryMu.Lock(); transportFailures++; retryMu.Unlock()
			}
			if err == nil {
				raw, readErr := io.ReadAll(io.LimitReader(res.Body, 1<<20))
				_ = res.Body.Close()
				if readErr == nil {
					switch {
					case res.StatusCode == http.StatusOK:
						var counts struct{ Accepted, Rejected int }
						if err := json.Unmarshal(raw, &counts); err != nil { return err }
						if counts.Accepted < 0 || counts.Rejected < 0 || counts.Accepted+counts.Rejected != len(sendEvents) {
							return fmt.Errorf("invalid admission counts: %+v", counts)
						}
						retryMu.Lock()
						reportedRejections += counts.Rejected
						if counts.Accepted == 0 { zeroAcceptedResponses++ } else if counts.Accepted < len(sendEvents) { partialResponses++ }
						retryMu.Unlock()
						if counts.Accepted == len(sendEvents) { return nil }
					case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
						retryMu.Lock(); transientResponses++; retryMu.Unlock()
						// Retry only transient responses; never silently accept them.
					default:
						return fmt.Errorf("unexpected admission status %d: %s", res.StatusCode, raw)
					}
				}
			}
			var received int64
			if retryMode == "full_db" {
				if err := runtime.WithContext(deadline).Model(&model.IngestReceipt{}).
					Where("tenant_id = ? AND event_id IN ?", tenant.ID, ids).Count(&received).Error; err == nil && received == batchSize {
					return nil
				}
			} else {
				// Both HTTP profiles query the same original ID set after an
				// incomplete/ambiguous response, including transient failures.
				lookup, err := http.NewRequestWithContext(deadline, http.MethodPost, lb.http+"/ingest/receipts", bytes.NewReader(lookupBody))
				if err != nil { return err }
				lookup.Header.Set("x-api-key",key)
				lookup.Header.Set("Content-Type","application/json")
				retryMu.Lock()
				receiptRequests++
				receiptBodyBytes += int64(len(lookupBody))
				retryMu.Unlock()
				r, err := client.Do(lookup)
				if err == nil {
					raw, readErr := io.ReadAll(io.LimitReader(r.Body,1<<20))
					_ = r.Body.Close()
					retryMu.Lock(); receiptResponseBytes += int64(len(raw)); retryMu.Unlock()
					if readErr == nil && r.StatusCode == http.StatusOK {
						var result struct { AdmittedEventIDs []string `json:"admitted_event_ids"` }
						if err := json.Unmarshal(raw,&result); err != nil { return err }
						if result.AdmittedEventIDs == nil { return fmt.Errorf("missing receipt lookup list") }
						seen := make(map[string]bool,len(result.AdmittedEventIDs))
						for _, id := range result.AdmittedEventIDs {
							if !requested[id] || seen[id] { return fmt.Errorf("unexpected/duplicate receipt %q",id) }
							seen[id] = true
							known[id] = true
						}
					} else if readErr == nil && r.StatusCode != http.StatusTooManyRequests && r.StatusCode < 500 {
						return fmt.Errorf("unexpected receipt lookup status %d: %s",r.StatusCode,raw)
					} else {
						retryMu.Lock(); receiptTransientFailures++; retryMu.Unlock()
					}
				} else {
					retryMu.Lock(); receiptTransientFailures++; retryMu.Unlock()
				}
				// A failed lookup never clears previously confirmed IDs or
				// counts as an empty successful result. Retention/erasure
				// are excluded from this short disposable test workload.
				received = int64(len(known))
				if received == batchSize { return nil }
			}
			select {
			case <-deadline.Done():
				return fmt.Errorf("worker %d round %d receipts=%d: %w", worker, round, received, deadline.Err())
			case <-time.After(100*time.Millisecond):
			}
		}
	}
	// Sample committed pending depth, not the number of submitted requests.
	type backlogSample struct { depth, ageMS int64; err error }
	sample := func(c context.Context) backlogSample {
		var row struct { Depth, AgeMS int64 }
		err := runtime.WithContext(c).Raw("SELECT COUNT(*) AS depth, COALESCE(MAX(EXTRACT(EPOCH FROM (CURRENT_TIMESTAMP - created_at))*1000),0)::bigint AS age_ms FROM pending_stream_events WHERE event_id LIKE ?", suffix+"-%").Scan(&row).Error
		return backlogSample{row.Depth, row.AgeMS, err}
	}
	samplerCtx, stopSampler := context.WithCancel(loadCtx)
	sampleResult := make(chan struct { peak, oldest, samples int64; err error }, 1)
	go func() {
		var stats struct { peak, oldest, samples int64; err error }
		defer func(){ sampleResult <- stats }()
		ticker := time.NewTicker(100*time.Millisecond)
		defer ticker.Stop()
		for {
			x := sample(samplerCtx)
			if x.err != nil {
				if samplerCtx.Err() == nil { stats.err = x.err }
				return
			}
			stats.samples++
			if x.depth > stats.peak { stats.peak = x.depth }
			if x.ageMS > stats.oldest { stats.oldest = x.ageMS }
			select { case <-samplerCtx.Done(): return; case <-ticker.C: }
		}
	}()
	defer stopSampler()
	// Scrape the surviving process directly before and after the workload.
	// The killed replica loses its in-memory counters; never subtract or
	// combine counters across restarts. These are survivor-only attempts.
	sampledAttempts := func() float64 {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.http+"/metrics/prometheus", nil)
		if err != nil { t.Fatal(err) }
		res, err := client.Do(req)
		if err != nil { t.Fatal(err) }
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if err != nil || res.StatusCode != http.StatusOK { t.Fatalf("metrics scrape: %d %v", res.StatusCode, err) }
		// CounterVec does not emit a series until its label is first used.
		if !strings.Contains(string(raw), "# TYPE ingest_events_total counter") {
			t.Fatal("ingestion metrics missing from survivor scrape")
		}
		const prefix = `ingest_events_total{status="sampled"} `
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, prefix) {
				fields := strings.Fields(strings.TrimPrefix(line, prefix))
				if len(fields) == 0 { t.Fatal("empty sampled metric") }
				v, err := strconv.ParseFloat(fields[0], 64)
				if err != nil { t.Fatal(err) }
				return v
			}
		}
		return 0
	}
	sampledBefore := sampledAttempts()
	startedAt := time.Now()
	for worker := 0; worker < producers; worker++ {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			run := func() error {
				for round := 0; round < rounds; round++ {
					if round == 1 {
						select {
						case <-beginCrash:
						case <-loadCtx.Done(): return loadCtx.Err()
						}
						crashRound <- struct{}{}
					}
					if round == rounds/2 {
						select {
						case <-crashComplete:
						case <-loadCtx.Done(): return loadCtx.Err()
						}
					}
					begin := time.Now()
					if err := postBatch(worker, round); err != nil { return err }
					retryMu.Lock(); batchLatencies = append(batchLatencies, time.Since(begin)); retryMu.Unlock()
					if round == 0 { firstDone <- struct{}{} }
					// Offered rate excludes retry and slower-request delays.
					select {
					case <-loadCtx.Done(): return loadCtx.Err()
					case <-time.After(interval-time.Since(begin)):
					}
				}
				return nil
			}
			results <- run()
		}(worker)
	}
	awaitBarrier := func(ch <-chan struct{}, label string) {
		t.Helper()
		for i := 0; i < producers; i++ {
			select {
			case <-ch:
			case err := <-results: t.Fatalf("%s: producer exited: %v", label, err)
			case <-loadCtx.Done(): t.Fatal(loadCtx.Err())
			}
		}
	}
	awaitBarrier(firstDone, "initial concurrent batches")
	close(beginCrash)
	awaitBarrier(crashRound, "concurrent producers entered crash round")
	crashAt := time.Now()
	if _, err := docker(ctx, "kill", "--signal", "KILL", a.name); err != nil { t.Fatal(err) }
	close(crashComplete)
	// Require a stable observed recovery, not a single lucky round-robin hit.
	consecutive = 0
	wait("load balancer stably recovers during workload", func() bool {
		status, backend := probe()
		if status == http.StatusOK && backend == "b" { consecutive++ } else { consecutive = 0 }
		return consecutive >= 5
	})
	routeRecovery := time.Since(crashAt)
	for i := 0; i < producers; i++ {
		select {
		case err := <-results:
			if err != nil { t.Fatal(err) }
		case <-loadCtx.Done(): t.Fatal(loadCtx.Err())
		}
	}
	workers.Wait()
	admitElapsed := time.Since(startedAt)
	atAdmission := sample(ctx)
	if atAdmission.err != nil { t.Fatal(atAdmission.err) }
	wait("all load events drained", func() bool { return count(&model.Event{}) == int64(finalEvents) })
	drainElapsed := time.Since(startedAt)
	stopSampler()
	stats := <-sampleResult
	if stats.err != nil || stats.samples == 0 { t.Fatalf("backlog sampler: %+v", stats) }
	if len(batchLatencies) != producers*rounds { t.Fatal("missing batch latency samples") }
	sort.Slice(batchLatencies, func(i,j int) bool { return batchLatencies[i] < batchLatencies[j] })
	p95 := batchLatencies[(95*len(batchLatencies)+99)/100-1]
	sampledDelta := sampledAttempts()-sampledBefore
	if sampledDelta < 0 { t.Fatal("survivor sampling counter reset") }
	if count(&model.IngestReceipt{}) != int64(finalEvents) {
		t.Fatal("unexpected final receipt count")
	}
	if err := db.Model(&model.PendingStreamEvent{}).Where("event_id LIKE ?", suffix+"-%").Count(&queued).Error; err != nil || queued != 0 {
		t.Fatalf("load pending: %d %v", queued, err)
	}
	if err := db.First(&persisted, "id = ?", canonicalSessionID).Error; err != nil || int64(persisted.EventCount) != int64(finalEvents) {
		t.Fatalf("load session count: %d %v", persisted.EventCount, err)
	}
	// Count alone is insufficient: compare the full expected identity set.
	for _, table := range []any{&model.Event{}, &model.IngestReceipt{}} {
		var got []string
		if err := db.Model(table).Where("tenant_id = ?", tenant.ID).Pluck("event_id", &got).Error; err != nil { t.Fatal(err) }
		expected := make(map[string]bool, finalEvents)
		for i := 0; i < finalEvents; i++ { expected[fmt.Sprintf("%s-%d", suffix, i)] = true }
		for _, id := range got {
			if !expected[id] { t.Fatalf("%T unexpected/duplicate ID %s", table, id) }
			delete(expected, id)
		}
		if len(expected) != 0 { t.Fatalf("%T missing %d IDs", table, len(expected)) }
	}
	for _, table := range []any{&model.AggregateCount{}, &model.EventBucket{}} {
		q := db.Model(table).Where("tenant_id = ?", tenant.ID)
		want := int64(2 + loadEvents)
		if _, ok := table.(*model.EventBucket); ok {
			q = q.Where("bucket = ?", "minute")
			want = int64(finalEvents)
		}
		var n int64
		if err := q.Select("COALESCE(SUM(count),0)").Scan(&n).Error; err != nil || n != want {
			t.Fatalf("load %T total: got %d want %d: %v", table, n, want, err)
		}
	}
	var summary struct { EventCount, StorageBytes int64 }
	if err := db.Raw("SELECT COALESCE(SUM(event_count),0) AS event_count, COALESCE(SUM(storage_bytes),0) AS storage_bytes FROM public.eye_monthly_event_usage WHERE tenant_id = ?", tenant.ID).
		Scan(&summary).Error; err != nil || summary.EventCount != int64(finalEvents) || summary.StorageBytes != 4*int64(finalEvents) {
		t.Fatalf("load quota summary: %+v %v", summary, err)
	}
	if retryMode == "selective_http" && knownAdmittedAttempts != 0 {
		t.Fatal("selective retry resent a confirmed ID")
	}
	if ingestEventAttempts < int64(loadEvents) { t.Fatal("missing ingestion attempts") }
	t.Logf("INGEST_RETRY_PROFILE mode=%s offered_events_per_second=%.0f rounds=%d drain_floor=%s adaptive_max=%s ingest_requests=%d ingest_event_attempts=%d extra_event_attempts=%d known_admitted_attempts=%d ingest_body_bytes=%d receipt_requests=%d receipt_transient_failures=%d receipt_body_bytes=%d receipt_response_bytes=%d request_body_bytes=%d confirmed_events_per_second=%.1f confirmed_batch_p95_ms=%d",
		retryMode, offered, rounds, drainFloor, adaptiveMax, ingestRequests, ingestEventAttempts, ingestEventAttempts-int64(loadEvents), knownAdmittedAttempts, ingestBodyBytes, receiptRequests, receiptTransientFailures, receiptBodyBytes, receiptResponseBytes, ingestBodyBytes+receiptBodyBytes, float64(loadEvents)/admitElapsed.Seconds(), p95.Milliseconds())
	t.Logf("INGEST_LOAD_FAILOVER producers=%d rounds=%d batch=%d offered_events_per_second=%.0f drain_floor=%s adaptive_max=%s retry_mode=%s events=%d persisted=%d receipts=%d pending=0 retries=%d transport_failures=%d transient_http=%d partial_responses=%d zero_accepted_responses=%d reported_rejections=%d survivor_sampled_attempts=%.0f admission_ms=%d confirmed_batch_p95_ms=%d actual_confirmed_events_per_second=%.1f sampled_peak_pending=%d sampled_oldest_pending_ms=%d pending_at_admission_end=%d backlog_samples=%d route_recovery_ms=%d drain_tail_ms=%d total_ms=%d",
		producers, rounds, batchSize, offered, drainFloor, adaptiveMax, retryMode, loadEvents, finalEvents, finalEvents, retryCount, transportFailures, transientResponses, partialResponses, zeroAcceptedResponses, reportedRejections, sampledDelta, admitElapsed.Milliseconds(), p95.Milliseconds(), float64(loadEvents)/admitElapsed.Seconds(), stats.peak, stats.oldest, atAdmission.depth, stats.samples, routeRecovery.Milliseconds(), (drainElapsed-admitElapsed).Milliseconds(), drainElapsed.Milliseconds())
}
