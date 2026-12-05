package handler

import (
	"context"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

type liveAdminCheckKey struct{}

// The shared key has no revocable session. Named and anonymous session
// tokens are checked against the shared database, including on idle streams.
func isAdminLivePath(path string) bool {
	switch path {
	case "/live-events","/live-session","/live-counters": return true
	}
	return false
}

func watchAdminSession(parent context.Context,db *gorm.DB,token string,session model.AdminSession)(context.Context,context.CancelFunc) {
	ctx,stop:=context.WithDeadline(parent,time.Unix(session.ExpiresAt,0))
	check:=func()bool {
		if ctx.Err()!=nil { return false }
		work,cancel:=context.WithTimeout(ctx,2*time.Second)
		defer cancel()
		current,ok:=authenticateAdmin(work,db,"","",token)
		if !ok || current.ID!=session.ID { stop();return false }
		return true
	}
	go func(){
		ticker:=time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done(): return
			case <-ticker.C: if !check() { return }
			}
		}
	}()
	return context.WithValue(ctx,liveAdminCheckKey{},check),stop
}

// Check immediately before writing each frame, not merely on the next poll.
func liveAdminAllowed(ctx context.Context) bool {
	if ctx.Err()!=nil { return false }
	if check,ok:=ctx.Value(liveAdminCheckKey{}).(func()bool);ok { return check() }
	return true
}
