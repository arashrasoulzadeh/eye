// The disposable kind fixture executes this probe inside the cluster so that
// service DNS and endpoint routing are tested, not a local port-forward.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 2 { return fmt.Errorf("usage: probe host request|live|watch|grpc-health|grpc-count ...") }
	host,command := args[0],args[1]
	ctx,cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if command == "grpc-health" || command == "grpc-count" {
		conn,err:=grpc.NewClient(host+":50052",grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err!=nil { return err }
		defer conn.Close()
		if command=="grpc-health" {
			res,err:=grpc_health_v1.NewHealthClient(conn).Check(ctx,&grpc_health_v1.HealthCheckRequest{Service:"eye.v1.Collector"})
			if err!=nil { return err }
			if res.GetStatus()!=grpc_health_v1.HealthCheckResponse_SERVING { return fmt.Errorf("grpc health not serving") }
			return nil
		}
		if len(args)!=3 { return fmt.Errorf("grpc-count needs tenant") }
		ctx=metadata.AppendToOutgoingContext(ctx,"x-admin-key",os.Getenv("FIXTURE_ADMIN_KEY"),service.LiveCounterModeKey,service.LiveCounterCommittedMode)
		stream,err:=eyev1.NewCollectorClient(conn).LiveCounters(ctx,&eyev1.LiveCountersRequest{TenantId:args[2]})
		if err!=nil { return err }
		header,err:=stream.Header()
		if err!=nil { return err }
		ack:=header.Get(service.LiveCounterAckKey)
		if len(ack)!=1 || ack[0]!=service.LiveCounterCommittedAck { return fmt.Errorf("unacknowledged committed counter") }
		res,err:=stream.Recv()
		if err!=nil { return err }
		return json.NewEncoder(os.Stdout).Encode(map[string]int64{"count":res.GetCount()})
	}
	client:=&http.Client{Timeout:45*time.Second}
	var method,path,body,auth string
	switch command {
	case "request":
		if len(args)<5 || len(args)>6 { return fmt.Errorf("request needs method path auth [body]") }
		method,path,auth=args[2],args[3],args[4]
		if len(args)==6 { body=args[5] }
	case "live","watch":
		if len(args)<3 || len(args)>4 { return fmt.Errorf("live/watch needs path [cursor]") }
		method,path,auth=http.MethodGet,args[2],"admin"
	default: return fmt.Errorf("unknown probe command")
	}
	req,err:=http.NewRequestWithContext(ctx,method,"http://"+host+":8080"+path,strings.NewReader(body))
	if err!=nil { return err }
	switch auth {
	case "admin": req.Header.Set("x-admin-key",os.Getenv("FIXTURE_ADMIN_KEY"))
	case "tenant": req.Header.Set("x-api-key",os.Getenv("FIXTURE_TENANT_KEY"))
	case "none":
	default: return fmt.Errorf("unknown auth mode")
	}
	if body!="" { req.Header.Set("Content-Type","application/json") }
	if command=="live" || command=="watch" {
		req.Header.Set("Accept","text/event-stream")
		if len(args)==4 { req.Header.Set("Last-Event-ID",args[3]) }
	}
	res,err:=client.Do(req)
	if err!=nil { return err }
	defer res.Body.Close()
	if res.StatusCode<200 || res.StatusCode>=300 { return fmt.Errorf("HTTP status %d on %s",res.StatusCode,path) }
	if command=="request" {
		_,err=io.Copy(os.Stdout,io.LimitReader(res.Body,1<<20))
		return err
	}
	if res.Header.Get("X-Eye-Live-Mode")!="durable-events-v1" || res.Header.Get("X-Eye-Live-Checkpoint-Version")!="2" { return fmt.Errorf("durable stream acknowledgement missing") }
	scanner:=bufio.NewScanner(res.Body)
	scanner.Buffer(make([]byte,4096),1<<20)
	var id,kind string
	for scanner.Scan() {
		line:=scanner.Text()
		if value,ok:=strings.CutPrefix(line,"id: ");ok { id=value }
		if value,ok:=strings.CutPrefix(line,"event: ");ok { kind=value }
		if value,ok:=strings.CutPrefix(line,"data: ");ok {
			payload:=json.RawMessage(value)
			if !json.Valid(payload) { return fmt.Errorf("invalid SSE JSON") }
			if err:=json.NewEncoder(os.Stdout).Encode(map[string]any{"id":id,"kind":kind,"data":payload});err!=nil { return err }
			if command=="live" { return nil }
			id,kind="",""
		}
	}
	if err:=scanner.Err();err!=nil { return err }
	if command=="watch" { return nil }
	return fmt.Errorf("stream ended before first frame")
}
