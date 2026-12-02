package eyesdk

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type receiptRetryError struct {
	err error
	notBefore time.Time
}
func (e *receiptRetryError) Error() string { return e.err.Error() }
func (e *receiptRetryError) Unwrap() error { return e.err }

func receiptTransientStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout,http.StatusTooManyRequests,http.StatusInternalServerError,http.StatusBadGateway,http.StatusServiceUnavailable,http.StatusGatewayTimeout:
		return true
	}
	return false
}

// Retry-After accepts delta-seconds and HTTP dates. Saturate very large
// positive values above the retry budget instead of overflowing duration.
func parseReceiptRetryAfter(header string, now time.Time) time.Time {
	header = strings.TrimSpace(header)
	if header=="" {return time.Time{}}
	digits:=true
	for _,r:=range header {if r<'0'||r>'9' {digits=false;break}}
	if digits {
		seconds,err:=strconv.ParseUint(header,10,64)
		if err!=nil || seconds>86400 {seconds=86400}
		return now.Add(time.Duration(seconds)*time.Second)
	}
	if when,err:=http.ParseTime(header);err==nil && when.After(now) {return when}
	return time.Time{}
}

// Equal jitter in [half, full] exponential backoff; caller has at most
// four waits, and the total ten-second chunk budget also bounds requests.
func receiptBackoff(attempt int) time.Duration {
	if attempt<1 {attempt=1}
	if attempt>5 {attempt=5}
	cap:=100*time.Millisecond*time.Duration(1<<(attempt-1))
	return cap/2+time.Duration(rand.Int64N(int64(cap/2)+1))
}

func (c *Client) flushReceiptChunk(ctx context.Context, chunk []Event) ([]Event,error) {
	ctx,cancel:=context.WithTimeout(ctx,10*time.Second)
	defer cancel()
	maxAttempts:=c.opts.ReceiptMaxAttempts
	if maxAttempts<1 {maxAttempts=1}
	if maxAttempts>5 {maxAttempts=5}
	pending:=chunk
	for attempt:=1; ; attempt++ {
		if ctx.Err()!=nil {return pending,ctx.Err()}
		next,err:=c.flushReceiptAttempt(ctx,pending)
		if err==nil {return nil,nil}
		pending=next
		var retry *receiptRetryError
		if attempt>=maxAttempts || !errors.As(err,&retry) {return pending,err}
		if ctx.Err()!=nil {return pending,ctx.Err()}
		delay:=receiptBackoff(attempt)
		if wait:=time.Until(retry.notBefore);wait>delay {delay=wait}
		deadline,_:=ctx.Deadline()
		// Never shorten Retry-After to squeeze in an extra attempt.
		if delay>=time.Until(deadline) {return pending,err}
		timer:=time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return pending,ctx.Err()
		case <-timer.C:
		}
	}
}
