package test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

func TestSessionsHandlerCreateAndList(t *testing.T) {
	db := newEventsTestDB(t)
	h := &handler.SessionsHandler{DB: db}

	body := strings.NewReader(`{"tenant_id":"t1"}`)
	req := httptest.NewRequest(http.MethodPost, "/sessions", body)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 creating session, got %d: %s", w.Code, w.Body.String())
	}
	var created struct {
		ID       string `json:"ID"`
		TenantID string `json:"TenantID"`
	}
	if err := json.NewDecoder(w.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.TenantID != "t1" {
		t.Fatalf("expected a generated session id for tenant t1, got %+v", created)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/sessions", nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.NewDecoder(w2.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Total != 1 {
		t.Fatalf("expected one session and total, got %+v", page)
	}
}

func TestSessionsHandlerCapturesUserAgentIPAndDeviceInfo(t *testing.T) {
	db := newEventsTestDB(t)
	h := &handler.SessionsHandler{DB: db}

	body := strings.NewReader(`{"tenant_id":"t1","device":{"platform":"MacIntel","language":"en-US","screen_width":1920,"screen_height":1080,"timezone":"Asia/Tehran"}}`)
	req := httptest.NewRequest(http.MethodPost, "/sessions", body)
	req.Header.Set("User-Agent", "Mozilla/5.0 (test-agent)")
	req.RemoteAddr = "203.0.113.7:54321"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var created struct {
		UserAgent  string `json:"UserAgent"`
		IP         string `json:"IP"`
		DeviceInfo string `json:"DeviceInfo"`
	}
	if err := json.NewDecoder(w.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.UserAgent != "Mozilla/5.0 (test-agent)" {
		t.Errorf("expected UserAgent captured from the request header, got %q", created.UserAgent)
	}
	if created.IP != "203.0.113.7" {
		t.Errorf("expected IP captured (port stripped) from RemoteAddr, got %q", created.IP)
	}
	var device map[string]any
	if err := json.Unmarshal([]byte(created.DeviceInfo), &device); err != nil {
		t.Fatalf("DeviceInfo should be valid JSON, got %q: %v", created.DeviceInfo, err)
	}
	if device["platform"] != "MacIntel" || device["timezone"] != "Asia/Tehran" {
		t.Errorf("expected client-supplied device fields preserved, got %+v", device)
	}
}

func TestSessionsHandlerPrefersXForwardedForOverRemoteAddr(t *testing.T) {
	db := newEventsTestDB(t)
	h := &handler.SessionsHandler{DB: db}

	body := strings.NewReader(`{"tenant_id":"t1"}`)
	req := httptest.NewRequest(http.MethodPost, "/sessions", body)
	req.Header.Set("X-Forwarded-For", "198.51.100.1, 10.0.0.1")
	req.RemoteAddr = "10.0.0.1:443"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var created struct {
		IP string `json:"IP"`
	}
	if err := json.NewDecoder(w.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.IP != "198.51.100.1" {
		t.Errorf("expected the leftmost X-Forwarded-For entry, got %q", created.IP)
	}
}

func TestSessionsHandlerPrivacyControlsOnCreateAndUpdate(t *testing.T) {
	db:=newEventsTestDB(t)
	for _,tc:=range []struct{name string;ip,ua,device bool}{
		{"ip",true,false,false},{"ua",false,true,false},{"device",false,false,true},{"all",true,true,true},
	}{
		t.Run(tc.name,func(t *testing.T){
			h:=&handler.SessionsHandler{DB:db,DisableIP:tc.ip,DisableUserAgent:tc.ua,DisableDeviceInfo:tc.device}
			req:=httptest.NewRequest(http.MethodPost,"/sessions",strings.NewReader(`{"tenant_id":"t1","device":{"platform":"test-device"}}`))
			req.Header.Set("X-Forwarded-For","198.51.100.1")
			req.Header.Set("User-Agent","test-agent")
			w:=httptest.NewRecorder()
			h.ServeHTTP(w,req)
			if w.Code!=200{t.Fatalf("create: %d %s",w.Code,w.Body.String())}
			var created model.Session
			if err:=json.NewDecoder(w.Body).Decode(&created);err!=nil{t.Fatal(err)}
			check:=func(row model.Session,ip,ua,platform string){
				t.Helper()
				if tc.ip {if row.IP!=""||row.Country!=""||row.City!=""||row.Region!=""||row.Timezone!=""||row.Latitude!=0||row.Longitude!=0{t.Fatal("IP/location retained")}} else if row.IP!=ip {t.Fatalf("IP=%q want %q",row.IP,ip)}
				if tc.ua {if row.UserAgent!=""{t.Fatal("UA retained")}} else if row.UserAgent!=ua{t.Fatalf("UA=%q want %q",row.UserAgent,ua)}
				if tc.device {if row.DeviceInfo!="{}"{t.Fatal("device retained")}} else if !strings.Contains(row.DeviceInfo,platform){t.Fatal("device missing")}
			}
			check(created,"198.51.100.1","test-agent","test-device")
			var persisted model.Session
			if err:=db.First(&persisted,"id = ?",created.ID).Error;err!=nil{t.Fatal(err)}
			check(persisted,"198.51.100.1","test-agent","test-device")
			// A previously collected location/metadata must not survive an
			// explicit update under the new suppression policy.
			if err:=db.Model(&persisted).Updates(map[string]any{"country":"US","region":"X","city":"Y","latitude":1.0,"longitude":2.0,"timezone":"UTC","ip":"203.0.113.8","user_agent":"old","device_info":`{"old":true}`}).Error;err!=nil{t.Fatal(err)}
			w=httptest.NewRecorder()
			h.ServeHTTP(w,httptest.NewRequest(http.MethodPatch,"/sessions?session_id="+created.ID,strings.NewReader(`{"ip":"203.0.113.9","user_agent":"new-agent","device":{"platform":"new-device"}}`)))
			if w.Code!=200{t.Fatalf("patch: %d %s",w.Code,w.Body.String())}
			if err:=json.NewDecoder(w.Body).Decode(&created);err!=nil{t.Fatal(err)}
			check(created,"203.0.113.9","new-agent","new-device")
			persisted=model.Session{}
			if err:=db.First(&persisted,"id = ?",created.ID).Error;err!=nil{t.Fatal(err)}
			check(persisted,"203.0.113.9","new-agent","new-device")
		})
	}
}

func TestSessionDevicePIIRedactedOnCreateAndUpdate(t *testing.T) {
	db:=newEventsTestDB(t)
	h:=&handler.SessionsHandler{DB:db,PIIFields:[]string{"private_field"},DetectPII:true}
	body:=`{"tenant_id":"t1","device":{"platform":"test","private_field":"custom-secret","nested":{" email ":"private-email"}}}`
	rec:=httptest.NewRecorder()
	h.ServeHTTP(rec,httptest.NewRequest(http.MethodPost,"/sessions",strings.NewReader(body)))
	if rec.Code!=200 { t.Fatalf("create: %d",rec.Code) }
	var s model.Session
	if err:=json.NewDecoder(rec.Body).Decode(&s);err!=nil { t.Fatal(err) }
	for _,method:=range []string{"GET","PATCH"} {
		var stored model.Session
		if method=="PATCH" {
			rec=httptest.NewRecorder()
			h.ServeHTTP(rec,httptest.NewRequest(http.MethodPatch,"/sessions?session_id="+s.ID,strings.NewReader(body)))
			if rec.Code!=200 { t.Fatalf("patch: %d",rec.Code) }
		}
		if err:=db.First(&stored,"id = ?",s.ID).Error;err!=nil { t.Fatal(err) }
		if strings.Contains(stored.DeviceInfo,"custom-secret")||strings.Contains(stored.DeviceInfo,"private-email")||!strings.Contains(stored.DeviceInfo,"platform")||strings.Count(stored.DeviceInfo,"[REDACTED]")!=2 { t.Fatal("device redaction failed") }
	}
}

func TestSessionCanonicalIdentityRespectsConfiguredPII(t *testing.T) {
	db := newEventsTestDB(t)
	for _, tc := range []struct {
		name string
		fields []string
		input, want string
	}{
		{"allowed",nil," synthetic-id ","synthetic-id"},
		{"snake case",[]string{" user_ID "},"synthetic-id",""},
		{"camel case",[]string{"UserId"},"synthetic-id",""},
		{"placeholder",nil,"[REDACTED]",""},
	}{
		t.Run(tc.name,func(t *testing.T){
			h:=&handler.SessionsHandler{DB:db,PIIFields:tc.fields}
			body,err:=json.Marshal(map[string]any{"tenant_id":"t1","user_id":tc.input})
			if err!=nil{t.Fatal(err)}
			w:=httptest.NewRecorder()
			h.ServeHTTP(w,httptest.NewRequest(http.MethodPost,"/sessions",strings.NewReader(string(body))))
			if w.Code!=200{t.Fatalf("create status=%d",w.Code)}
			var created model.Session
			if err:=json.NewDecoder(w.Body).Decode(&created);err!=nil{t.Fatal(err)}
			var stored model.Session
			if err:=db.First(&stored,"id = ?",created.ID).Error;err!=nil{t.Fatal(err)}
			if created.UserID!=tc.want||stored.UserID!=tc.want{t.Fatal("canonical identity policy mismatch")}
			if len(tc.fields)>0 {
				// Explicit session updates under the suppression policy clear a
				// previously collected canonical identifier, not all historical data.
				if err:=db.Model(&stored).Update("user_id","old-synthetic-id").Error;err!=nil{t.Fatal(err)}
				w=httptest.NewRecorder()
				h.ServeHTTP(w,httptest.NewRequest(http.MethodPatch,"/sessions?session_id="+created.ID,strings.NewReader("{}")))
				if w.Code!=200{t.Fatalf("patch status=%d",w.Code)}
				if err:=json.NewDecoder(w.Body).Decode(&created);err!=nil{t.Fatal(err)}
				if err:=db.First(&stored,"id = ?",created.ID).Error;err!=nil{t.Fatal(err)}
				if created.UserID!=""||stored.UserID!=""{t.Fatal("suppressed identity retained after update")}
			}
		})
	}
}

func TestSessionWriteErrorsDoNotExposeDatabaseDetails(t *testing.T) {
	db := newEventsTestDB(t)
	const detail = "synthetic-private-database-detail"
	h := &handler.SessionsHandler{DB: db, SetTenantContext: func(*gorm.DB, string) error {
		return errors.New(detail)
	}}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(`{"tenant_id":"t1"}`)))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), detail) {
		t.Fatalf("scope failure status=%d body=%q", w.Code, w.Body.String())
	}
	h.SetTenantContext = nil
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(`{"tenant_id":"t1"}`)))
	if w.Code != http.StatusOK {
		t.Fatalf("create fixture: %d", w.Code)
	}
	var session model.Session
	if err := json.NewDecoder(w.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Create().Before("gorm:create").Register("fixture:session-create-error", func(tx *gorm.DB) {
		tx.AddError(errors.New(detail))
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("fixture:session-update-error", func(tx *gorm.DB) {
		tx.AddError(errors.New(detail))
	}); err != nil {
		t.Fatal(err)
	}
	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/sessions", strings.NewReader(`{"tenant_id":"t1"}`)),
		httptest.NewRequest(http.MethodPatch, "/sessions?session_id="+session.ID, strings.NewReader(`{"user_agent":"fixture"}`)),
	} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, request)
		if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), detail) {
			t.Fatalf("%s failure status=%d body=%q", request.Method, w.Code, w.Body.String())
		}
	}
}
