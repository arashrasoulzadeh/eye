package eyesdk

import (
 "bytes"
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "net/url"
 "strconv"
)

type Player struct {
 ID string `json:"player_id"`
 Key string `json:"player_key"`
 Anonymous bool `json:"anonymous"`
 Created bool `json:"created"`
}
type Standing struct {
 ID string `json:"player_id"`
 Rank *int `json:"rank"`
 Score float64 `json:"score"`
 Change int `json:"rank_change"`
 InTop bool `json:"in_top"`
}
type Standings struct {
 Top []Standing `json:"top"`
 Me *Standing `json:"me"`
 Players int `json:"total_players"`
 Period string `json:"period"`
}

func (c *Client) playerRequest(ctx context.Context,path,key string,body []byte,out any)error{
 method:=http.MethodGet
 if body!=nil {method=http.MethodPost}
 req,err:=http.NewRequestWithContext(ctx,method,c.opts.Endpoint+path,bytes.NewReader(body))
 if err!=nil{return err}
 query:=req.URL.Query()
 query.Set("tenant_id",c.opts.TenantID)
 req.URL.RawQuery=query.Encode()
 req.Header.Set("x-api-key",c.opts.APIKey)
 req.Header.Set("Content-Type","application/json")
 if key!="" {req.Header.Set("Authorization","Bearer "+key)}
 res,err:=c.http.Do(req)
 if err!=nil{return err}
 defer res.Body.Close()
 if res.StatusCode!=http.StatusOK {return fmt.Errorf("eye player request: %d",res.StatusCode)}
 return json.NewDecoder(res.Body).Decode(out)
}

// ResolvePlayer binds the session. Persist Key separately for each tenant and player.
func (c *Client) ResolvePlayer(ctx context.Context,key,ticket string)(Player,error){
 var p Player
 sid,err:=c.EnsureSession(ctx)
 if err!=nil{return p,err}
 body,err:=json.Marshal(map[string]string{"session_id":sid,"identity_token":ticket})
 if err!=nil{return p,err}
 path:="/players/resolve"
 if key!="" && ticket!="" {path="/players/link"}
 err=c.playerRequest(ctx,path,key,body,&p)
 return p,err
}

func (c *Client) Leaderboard(ctx context.Context,id,key string,limit int)(Standings,error){
 var s Standings
 if id=="" || id=="." || id==".." {return s,fmt.Errorf("invalid board")}
 if limit==0 {limit=10}
 err:=c.playerRequest(ctx,"/leaderboards/"+url.PathEscape(id)+"/standings?limit="+strconv.Itoa(limit),key,nil,&s)
 return s,err
}
