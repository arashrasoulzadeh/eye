package test

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func adminLifecycleDB(t *testing.T) (*gorm.DB,*gorm.DB) {
	t.Helper()
	path:=filepath.Join(t.TempDir(),"admin.db")
	writer,err:=gorm.Open(sqlite.Open(path),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	reader,err:=gorm.Open(sqlite.Open(path),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	for _,db:=range []*gorm.DB{writer,reader} {
		pool,err:=db.DB()
		if err!=nil { t.Fatal(err) }
		pool.SetMaxOpenConns(1)
		t.Cleanup(func(){ _=pool.Close() })
	}
	if err:=writer.AutoMigrate(&model.AdminUser{},&model.AdminSession{});err!=nil { t.Fatal(err) }
	return writer,reader
}

func makeAdminSession(t *testing.T, db *gorm.DB, id,user,email string,expires int64) string {
	t.Helper()
	token:="fixture-token-"+id
	hash:=sha256.Sum256([]byte(token))
	session:=model.AdminSession{ID:id,UserID:user,Email:email,TokenHash:hex.EncodeToString(hash[:]),ExpiresAt:expires}
	if err:=db.Create(&session).Error;err!=nil { t.Fatal(err) }
	return token
}

func TestAdminSessionIdentityCannotBeForgedOrReused(t *testing.T) {
	writer,reader:=adminLifecycleDB(t)
	user:=model.AdminUser{ID:"viewer-id",Email:"viewer@example.test",Status:"active",Role:"viewer"}
	if err:=writer.Create(&user).Error;err!=nil { t.Fatal(err) }
	if err:=writer.Create(&model.AdminUser{ID:"owner-id",Email:"owner@example.test",Status:"active",Role:"owner"}).Error;err!=nil { t.Fatal(err) }
	expires:=time.Now().Add(time.Hour).Unix()
	named:=makeAdminSession(t,writer,"named",user.ID,user.Email,expires)
	anonymous:=makeAdminSession(t,writer,"anonymous","","",expires)
	legacy:=makeAdminSession(t,writer,"legacy","",user.Email,expires)
	orphan:=makeAdminSession(t,writer,"orphan","missing","",expires)
	resolve:=func(email string)(string,bool) {
		var u model.AdminUser
		err:=reader.Where("email = ? AND status = ?",email,"active").First(&u).Error
		return u.Role,err==nil
	}
	read:=handler.AdminSessionAuth(reader,"shared",http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("identity",r.Header.Get("x-admin-email"))
		w.WriteHeader(204)
	}))
	privileged:=handler.AdminSessionRoleAuth(reader,"shared",resolve,[]string{"owner"},http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)}))
	request:=func(h http.Handler,token,key,email string,want int) *httptest.ResponseRecorder {
		t.Helper()
		r:=httptest.NewRequest("GET","/query",nil)
		if token!="" { r.Header.Set("x-admin-session",token) }
		if key!="" { r.Header.Set("x-admin-key",key) }
		if email!="" { r.Header.Set("x-admin-email",email) }
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,r)
		if w.Code!=want { t.Fatalf("status %d want %d",w.Code,want) }
		return w
	}
	if w:=request(read,named,"","owner@example.test",204);w.Header().Get("identity")!=user.Email { t.Fatal("spoofed session identity") }
	request(privileged,named,"","owner@example.test",403)
	request(read,legacy,"","owner@example.test",401)
	request(read,orphan,"","",401)
	if w:=request(read,anonymous,"","owner@example.test",204);w.Header().Get("identity")!="" { t.Fatal("anonymous session accepted client identity") }
	if w:=request(read,"","shared","owner@example.test",204);w.Header().Get("identity")!="" { t.Fatal("shared key accepted client identity") }
	request(privileged,anonymous,"","",204)
	request(privileged,"","shared","",204)
	if err:=writer.Model(&user).Update("email","changed@example.test").Error;err!=nil { t.Fatal(err) }
	if w:=request(read,named,"","",204);w.Header().Get("identity")!="changed@example.test" { t.Fatal("did not resolve current account") }
	request(read,legacy,"","",401)
	if err:=writer.Model(&user).Update("status","suspended").Error;err!=nil { t.Fatal(err) }
	request(read,named,"","",401)
	if err:=writer.Model(&user).Update("status","active").Error;err!=nil { t.Fatal(err) }
	if err:=writer.Delete(&user).Error;err!=nil { t.Fatal(err) }
	request(read,named,"","",401)
}

func TestAdminSSEStopsOnRemoteRevocationAndExpiry(t *testing.T) {
	writer,reader:=adminLifecycleDB(t)
	hub:=service.NewLiveCounterHub()
	hub.Increment("tenant-a")
	h:=handler.AdminSessionAuth(reader,"shared",&handler.LiveCountersHandler{Hub:hub})
	srv:=httptest.NewServer(h)
	defer srv.Close()
	client:=&http.Client{Timeout:8*time.Second}
	for _,action:=range []string{"revoke","suspend","expire"} {
		t.Run(action,func(t *testing.T){
			user:=model.AdminUser{ID:action,Email:action+"@example.test",Role:"admin",Status:"active"}
			if err:=writer.Create(&user).Error;err!=nil { t.Fatal(err) }
			expiry:=time.Now().Add(time.Hour).Unix()
			if action=="expire" { expiry=time.Now().Add(3*time.Second).Unix() }
			token:=makeAdminSession(t,writer,"session-"+action,user.ID,user.Email,expiry)
			req,err:=http.NewRequestWithContext(context.Background(),"GET",srv.URL+"/live-counters?tenant_id=tenant-a",nil)
			if err!=nil { t.Fatal(err) }
			req.Header.Set("x-admin-session",token)
			resp,err:=client.Do(req)
			if err!=nil { t.Fatal(err) }
			defer resp.Body.Close()
			if resp.StatusCode!=200 { t.Fatalf("stream status %d",resp.StatusCode) }
			scanner:=bufio.NewScanner(resp.Body)
			if !scanner.Scan() || !strings.HasPrefix(scanner.Text(),"data: ") { t.Fatalf("initial stream frame: %s",scanner.Text()) }
			switch action {
			case "revoke":
				if err:=handler.RevokeAdminSession(writer,token);err!=nil { t.Fatal(err) }
			case "suspend":
				if err:=writer.Model(&user).Update("status","suspended").Error;err!=nil { t.Fatal(err) }
			case "expire":
				time.Sleep(time.Until(time.Unix(expiry,0))+50*time.Millisecond)
			}
			// A notification after invalidation must never leak the next count,
			// even before the idle revocation poll has fired.
			hub.Increment("tenant-a")
			for scanner.Scan() {
				if strings.HasPrefix(scanner.Text(),"data: ") { t.Fatalf("invalidated stream emitted %s",scanner.Text()) }
			}
			if err:=scanner.Err();err!=nil { t.Fatalf("stream failed to close promptly: %v",err) }
		})
	}
	// Idle streams must close even when the hub produces no updates.
	token:=makeAdminSession(t,writer,"idle","","",time.Now().Add(time.Hour).Unix())
	r,_:=http.NewRequest("GET",fmt.Sprintf("%s/live-counters?tenant_id=tenant-a",srv.URL),nil)
	r.Header.Set("x-admin-session",token)
	res,err:=client.Do(r)
	if err!=nil { t.Fatal(err) }
	defer res.Body.Close()
	if err:=handler.RevokeAdminSession(writer,token);err!=nil { t.Fatal(err) }
	scanner:=bufio.NewScanner(res.Body)
	for scanner.Scan() {}
	if err:=scanner.Err();err!=nil { t.Fatalf("idle revoked stream remained open: %v",err) }
}

func TestAccountSuspensionPermanentlyRevokesExistingSession(t *testing.T) {
	writer,reader:=adminLifecycleDB(t)
	user:=model.AdminUser{ID:"u",Email:"u@example.test",Status:"active",Role:"admin"}
	if err:=writer.Create(&user).Error;err!=nil { t.Fatal(err) }
	token:=makeAdminSession(t,writer,"s",user.ID,user.Email,time.Now().Add(time.Hour).Unix())
	h:=&handler.AdminUsersHandler{DB:writer}
	for _,state:=range []string{"suspended","active"} {
		rec:=httptest.NewRecorder()
		body:=fmt.Sprintf(`{"email":"u@example.test","name":"U","role":"admin","status":%q}`,state)
		h.ServeHTTP(rec,httptest.NewRequest("PUT","/admin-users/u",strings.NewReader(body)))
		if rec.Code!=200 { t.Fatalf("account update %s: %d %s",state,rec.Code,rec.Body.String()) }
	}
	read:=handler.AdminSessionAuth(reader,"shared",http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){t.Error("reactivated account resurrected old session");w.WriteHeader(204)}))
	req:=httptest.NewRequest("GET","/query",nil)
	req.Header.Set("x-admin-session",token)
	rec:=httptest.NewRecorder()
	read.ServeHTTP(rec,req)
	if rec.Code!=401 { t.Fatalf("revived status %d",rec.Code) }
	mint:=&handler.AdminSessionsHandler{DB:writer,AdminKey:"shared"}
	for _,body:=range []string{`{"email":`,`{"email":"u@example.test","user_id":"different"}`} {
		req:=httptest.NewRequest("POST","/admin-sessions",strings.NewReader(body))
		req.Header.Set("x-admin-key","shared")
		res:=httptest.NewRecorder()
		mint.ServeHTTP(res,req)
		if res.Code!=400 && res.Code!=403 { t.Fatalf("invalid mint request admitted: %d",res.Code) }
	}
}

func TestWorkspaceRoleMutationBoundary(t *testing.T) {
	writer,reader:=adminLifecycleDB(t)
	tokens:=map[string]string{}
	for _,role:=range []string{"owner","admin","analyst","viewer","unknown"} {
		u:=model.AdminUser{ID:role,Email:role+"@example.test",Role:role,Status:"active"}
		if err:=writer.Create(&u).Error;err!=nil { t.Fatal(err) }
		tokens[role]=makeAdminSession(t,writer,"session-"+role,u.ID,u.Email,time.Now().Add(time.Hour).Unix())
	}
	tokens["anonymous"]=makeAdminSession(t,writer,"anonymous","","",time.Now().Add(time.Hour).Unix())
	h:=handler.AdminWorkspaceAuth(reader,"shared",http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)}))
	for _,role:=range []string{"owner","admin","analyst","viewer","unknown","anonymous","shared"} {
		for _,tc:=range []struct{method,path string;read bool}{
			{"GET","/query",true},{"HEAD","/metrics",true},{"POST","/analytics/funnel",true},
			{"POST","/analytics/ask",true},{"POST","/schemas/schema-a/compatibility",true},
   {"POST","/schemas/schema-a",false},{"POST","/schemas/a/b/compatibility",false},
   {"POST","/replay",false},{"DELETE","/compliance/erase",false},
			{"PUT","/settings",false},{"POST","/tenants/t/rotate-key",false},
			{"POST","/intelligence/users?action=train",false},{"POST","/analytics/views",false},
			{"POST","/analytics/funnel/pinned",false},
		} {
			r:=httptest.NewRequest(tc.method,tc.path,nil)
			r.Header.Set("x-admin-key","shared")
			r.Header.Set("x-admin-email","owner@example.test")
			if role!="shared" { r.Header.Set("x-admin-session",tokens[role]) }
			w:=httptest.NewRecorder()
			h.ServeHTTP(w,r)
			want:=204
			if role=="unknown" { want=401 } else if (role=="viewer"||role=="analyst")&&!tc.read { want=403 }
			if w.Code!=want { t.Fatalf("%s %s %s: got %d want %d",role,tc.method,tc.path,w.Code,want) }
		}
	}
}

func TestAdminSessionMintRejectsTrailingInputAndPreventsCaching(t *testing.T) {
	writer, _ := adminLifecycleDB(t)
	h := &handler.AdminSessionsHandler{DB: writer, AdminKey: "shared"}
	call := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/admin-sessions", strings.NewReader(body))
		req.Header.Set("x-admin-key", "shared")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for _, body := range []string{
		`{}{}`, `{} trailing`, `null`, `{"unexpected":"value"}`,
		"{}" + strings.Repeat(" ", 17<<10),
	} {
		w := call(body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("malformed request of length %d returned %d", len(body), w.Code)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Error("session response must not be cached")
		}
	}
	var count int64
	if err := writer.Model(&model.AdminSession{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("malformed requests created %d sessions (%v)", count, err)
	}
	for _, body := range []string{"", "{}", "{} \n\t"} {
		w := call(body)
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" ||
			w.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("valid mint status=%d headers=%v", w.Code, w.Header())
		}
		var response struct { Token string }
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Token == "" {
			t.Fatal("valid mint did not return a token")
		}
	}
}

func TestAdminSessionCredentialBoundaries(t *testing.T) {
	writer, _ := adminLifecycleDB(t)
	h := &handler.AdminSessionsHandler{DB: writer, AdminKey: "shared"}
	token := makeAdminSession(t, writer, "revoke-fixture", "", "", time.Now().Add(time.Hour).Unix())
	call := func(method string, keys, tokens []string, ctx context.Context) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/admin-sessions", nil).WithContext(ctx)
		for _, key := range keys { req.Header.Add("x-admin-key", key) }
		for _, value := range tokens { req.Header.Add("x-admin-session", value) }
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Header().Get("Cache-Control") != "no-store" { t.Error("admin session response must not be cached") }
		return w
	}
	ctx := context.Background()
	for _, tc := range []struct {
		method string
		keys, tokens []string
	}{
		{http.MethodPost, []string{"shared","wrong"}, nil},
		{http.MethodPost, []string{"shared","shared"}, nil},
		{http.MethodPost, []string{"shared"}, []string{"a","b"}},
		{http.MethodDelete, nil, []string{token,"different"}},
		{http.MethodDelete, nil, []string{token,token}},
		{http.MethodDelete, []string{"shared","wrong"}, []string{token}},
	} {
		if w := call(tc.method, tc.keys, tc.tokens, ctx); w.Code != http.StatusUnauthorized {
			t.Errorf("ambiguous %s credentials returned %d", tc.method, w.Code)
		}
	}
	var rows []model.AdminSession
	if err := writer.Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].RevokedAt != 0 {
		t.Fatalf("ambiguous credentials modified session state: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if w := call(http.MethodDelete,nil,[]string{token},cancelled); w.Code != 500 || w.Body.String() != "admin session revocation unavailable\n" {
		t.Fatalf("cancelled revocation: %d %q",w.Code,w.Body.String())
	}
	var stored model.AdminSession
	if err := writer.First(&stored,"id = ?","revoke-fixture").Error; err != nil || stored.RevokedAt != 0 {
		t.Fatalf("cancelled revocation changed state: %v",err)
	}
	for _, values := range [][]string{{token},{token},{"unknown"},nil} {
		if w := call(http.MethodDelete,nil,values,ctx); w.Code != http.StatusNoContent {
			t.Fatalf("idempotent revocation returned %d",w.Code)
		}
	}
	if err := writer.First(&stored,"id = ?","revoke-fixture").Error; err != nil || stored.RevokedAt == 0 {
		t.Fatal("valid token was not revoked")
	}
	if w := call(http.MethodPost,[]string{"shared"},nil,ctx); w.Code != 200 {
		t.Fatal("valid single-key mint failed")
	}
	if err := writer.Migrator().DropTable(&model.AdminSession{}); err != nil { t.Fatal(err) }
	if w := call(http.MethodDelete,nil,[]string{token},ctx); w.Code != 500 || w.Body.String() != "admin session revocation unavailable\n" {
		t.Fatalf("database error disclosed: %d %q",w.Code,w.Body.String())
	}
}

func TestAdminAccountRequestBoundaries(t *testing.T) {
	writer, _ := adminLifecycleDB(t)
	user := model.AdminUser{ID:"boundary-user",Email:"boundary@example.test",Name:"Original",Role:"viewer",Status:"active"}
	if err:=writer.Create(&user).Error;err!=nil { t.Fatal(err) }
	makeAdminSession(t,writer,"boundary-session",user.ID,user.Email,time.Now().Add(time.Hour).Unix())
	h:= &handler.AdminUsersHandler{DB:writer}
	call:=func(method,path,body string,ctx context.Context)*httptest.ResponseRecorder {
		t.Helper()
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,httptest.NewRequest(method,path,strings.NewReader(body)).WithContext(ctx))
		if w.Header().Get("Cache-Control")!="no-store" { t.Errorf("%s %s response cacheable",method,path) }
		return w
	}
	ctx:=context.Background()
	valid:=`{"email":"new@example.test","name":"Changed","role":"admin","status":"suspended"}`
	for _,method:=range []string{http.MethodPost,http.MethodPut} {
		path:="/admin-users"
		if method==http.MethodPut { path+="/"+user.ID }
		for _,tc:=range []struct{body string;status int}{
			{valid+" {}",400},{valid+" trailing",400},{"null",400},{"[]",400},{"",400},
			{valid+strings.Repeat(" ",16<<10),413},
		} {
			if w:=call(method,path,tc.body,ctx);w.Code!=tc.status {
				t.Errorf("%s body length %d status=%d want=%d",method,len(tc.body),w.Code,tc.status)
			}
		}
	}
	var users []model.AdminUser
	if err:=writer.Find(&users).Error;err!=nil || len(users)!=1 || users[0].Email!=user.Email || users[0].Name!=user.Name || users[0].Role!=user.Role || users[0].Status!=user.Status {
		t.Fatalf("rejected mutations changed accounts: %v",err)
	}
	var session model.AdminSession
	if err:=writer.First(&session,"id = ?","boundary-session").Error;err!=nil || session.RevokedAt!=0 {
		t.Fatal("rejected mutations revoked an existing session")
	}
	if w:=call(http.MethodGet,"/admin-users?page=true","",ctx);w.Code!=200 { t.Fatalf("valid list status=%d",w.Code) }
	if w:=call(http.MethodPost,"/admin-users",`{"email":"invite@example.test"} `,ctx);w.Code!=201 || !strings.Contains(w.Body.String(),"invitation_token") {
		t.Fatalf("valid invitation status=%d",w.Code)
	}
	if w:=call(http.MethodPut,"/admin-users/"+user.ID,valid+" ",ctx);w.Code!=200 { t.Fatalf("valid update status=%d",w.Code) }
	if err:=writer.First(&session,"id = ?","boundary-session").Error;err!=nil || session.RevokedAt==0 { t.Fatal("valid status change did not revoke session") }
	cancelled,cancel:=context.WithCancel(ctx)
	cancel()
	for _,tc:=range []struct{method,path,body,message string;status int}{
		{http.MethodGet,"/admin-users","", "admin account list unavailable\n",500},
		{http.MethodGet,"/admin-users?page=true","", "admin account list unavailable\n",500},
		{http.MethodPost,"/admin-users",`{"email":"cancelled@example.test"}`,"admin account creation failed\n",400},
		{http.MethodPut,"/admin-users/"+user.ID,valid,"admin account update failed\n",400},
		{http.MethodDelete,"/admin-users/"+user.ID,"","admin account deletion failed\n",500},
	} {
		w:=call(tc.method,tc.path,tc.body,cancelled)
		if w.Code!=tc.status || w.Body.String()!=tc.message { t.Errorf("cancelled %s returned %d %q",tc.method,w.Code,w.Body.String()) }
	}
	if w:=call(http.MethodDelete,"/admin-users/"+user.ID,"",ctx);w.Code!=204 { t.Fatalf("valid delete status=%d",w.Code) }
}
