package handler

import (
	"context"
	"time"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

const adminGRPCAuthTimeout = 2*time.Second

// Revalidate revocable sessions before each emitted response, not only at
// stream creation. An idle session stream also inherits the token expiry.
type adminSessionStream struct {
	grpc.ServerStream
	ctx context.Context
	db *gorm.DB
	token string
	sessionID string
}
func (s *adminSessionStream) Context() context.Context { return s.ctx }
func (s *adminSessionStream) SendMsg(message any) error {
	ctx,cancel:=context.WithTimeout(s.ctx,adminGRPCAuthTimeout)
	defer cancel()
	session,ok:=authenticateAdmin(ctx,s.db,"","",s.token)
	if !ok || session.ID!=s.sessionID { return status.Error(codes.Unauthenticated,"admin authentication required") }
	return s.ServerStream.SendMsg(message)
}

// AdminGRPCStreamAuth protects the DB-backed analytics reads with the same
// admin credentials as REST. Ingestion API keys are intentionally not read
// credentials: browser SDKs may expose those keys. Health probes and service
// reflection do not carry analytics data and retain their existing contract.
func AdminGRPCStreamAuth(db *gorm.DB, legacyKey string) grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
		switch info.FullMethod {
		case eyev1.Collector_QueryStream_FullMethodName,eyev1.Collector_LiveCounters_FullMethodName:
		default: return next(srv,stream)
		}
		md,_:=metadata.FromIncomingContext(stream.Context())
		keys,tokens:=md.Get("x-admin-key"),md.Get("x-admin-session")
		if len(keys)>1 || len(tokens)>1 { return status.Error(codes.Unauthenticated,"admin authentication required") }
		var key,token string
		if len(keys)==1 { key=keys[0] }
		if len(tokens)==1 { token=tokens[0] }
		if token!="" { key="" }
		ctx,cancel:=context.WithTimeout(stream.Context(),adminGRPCAuthTimeout)
		session,ok:=authenticateAdmin(ctx,db,legacyKey,key,token)
		cancel()
		if !ok { return status.Error(codes.Unauthenticated,"admin authentication required") }
		if session.ID=="" { return next(srv,stream) }
		sessionCtx,stop:=watchAdminSession(stream.Context(),db,token,session.AdminSession)
		defer stop()
		return next(srv,&adminSessionStream{ServerStream:stream,ctx:sessionCtx,db:db,token:token,sessionID:session.ID})
	}
}
