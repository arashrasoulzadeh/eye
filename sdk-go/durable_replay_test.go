package eyesdk

import (
 "context"
 "path/filepath"
 "testing"
 "time"
)

func TestDurableAutoReplayCancellation(t *testing.T) {
 c, err := NewDurableClient(DurableOptions{Endpoint:"https://example.test",APIKey:"key",TenantID:"tenant",QueuePath:filepath.Join(t.TempDir(),"queue.json")})
 if err != nil { t.Fatal(err) }
 defer c.Close()
 ctx,cancel := context.WithCancel(context.Background())
 defer cancel()
 if _,err := c.StartAutoReplay(ctx,0,nil); err == nil { t.Fatal("invalid interval accepted") }
 done,err := c.StartAutoReplay(ctx,time.Second,nil)
 if err != nil { t.Fatal(err) }
 cancel()
 select {
 case <-done:
 case <-time.After(time.Second): t.Fatal("replay did not stop")
 }
}
