package main

import (
 "context"
 "google.golang.org/grpc/metadata"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestProxyDoesNotFollowCredentialBearingRedirect(t *testing.T) {
	called := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		called=true
		w.Write([]byte(`{"accepted":1,"rejected":0}`))
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("x-api-key")!="synthetic-fixture"{t.Error("original credential missing")}
		http.Redirect(w,r,target.URL,http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	s:=newServer()
	s.apiURL=source.URL
	_,err:=s.Ingest(ctxWithKey("synthetic-fixture"), &eyev1.IngestRequest{Events:[]*eyev1.Event{{EventId:"one"}}})
	if status.Code(err)!=codes.Unavailable||called{t.Fatal("redirect was followed or not rejected")}
}

func TestProxyStatusAndResponseValidation(t *testing.T){
	for _,tc:=range []struct{httpStatus int; body string; want codes.Code}{
		{401,"private response",codes.Unauthenticated},
		{403,"private response",codes.PermissionDenied},
		{429,"private response",codes.ResourceExhausted},
		{413,"private response",codes.ResourceExhausted},
		{400,"private response",codes.InvalidArgument},
		{503,"private response",codes.Unavailable},
		{200,`{"accepted":1,"rejected":0}`,codes.OK},
		{200,`{"accepted":0}`,codes.Internal},
		{200,`{"accepted":-1,"rejected":2}`,codes.Internal},
		{200,`{"accepted":2,"rejected":0}`,codes.Internal},
		{200,`{"accepted":1,"rejected":0} {}`,codes.Internal},
		{200,strings.Repeat("x",1024*1024+1),codes.Unavailable},
	}{
		t.Run(fmt.Sprint(tc.httpStatus,"-",tc.want),func(t *testing.T){
			upstream:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				w.WriteHeader(tc.httpStatus)
				w.Write([]byte(tc.body))
			}))
			defer upstream.Close()
			s:=newServer()
			s.apiURL=upstream.URL
			resp,err:=s.Ingest(ctxWithKey("synthetic-fixture"),&eyev1.IngestRequest{Events:[]*eyev1.Event{{EventId:"one"}}})
			if status.Code(err)!=tc.want{t.Fatalf("status=%v want=%v",status.Code(err),tc.want)}
			if err!=nil && strings.Contains(err.Error(),"private response"){t.Fatal("raw upstream response leaked")}
			if tc.want==codes.OK&&(resp.GetAccepted()!=1||resp.GetRejected()!=0){t.Fatal("invalid acknowledgement")}
		})
	}
}

func TestProxySessionRejectsMissingID(t *testing.T){
	upstream:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Write([]byte("{}"))}))
	defer upstream.Close()
	s:=newServer()
	s.apiURL=upstream.URL
	if _,err:=s.CreateSession(ctxWithKey("synthetic-fixture"),&eyev1.CreateSessionRequest{TenantId:"fixture"});status.Code(err)!=codes.Internal{t.Fatal("missing session ID accepted")}
}

func TestProxyRejectsRepeatedTenantCredentials(t *testing.T) {
 called:=false
 upstream:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){called=true;w.Write([]byte(`{"ID":"unexpected"}`))}))
 defer upstream.Close()
 s:=newServer();s.apiURL=upstream.URL
 ctx:=metadata.NewIncomingContext(context.Background(),metadata.Pairs("x-api-key","key","x-api-key","other"))
 if _,err:=s.CreateSession(ctx,&eyev1.CreateSessionRequest{TenantId:"fixture"});status.Code(err)!=codes.Unauthenticated||called{t.Fatal("duplicate credential was forwarded")}
 if _,err:=s.Ingest(ctx,&eyev1.IngestRequest{Events:[]*eyev1.Event{{EventId:"event"}}});status.Code(err)!=codes.Unauthenticated||called{t.Fatal("duplicate ingest credential was forwarded")}
}
