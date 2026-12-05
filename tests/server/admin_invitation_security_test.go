package test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
)

func TestAdminInvitationConcurrentAcceptance(t *testing.T) {
	writer,reader:=adminLifecycleDB(t)
	users:=&handler.AdminUsersHandler{DB:writer}
	rec:=httptest.NewRecorder()
	users.ServeHTTP(rec,httptest.NewRequest("POST","/admin-users",strings.NewReader(`{"email":"invite@example.test","role":"viewer"}`)))
	var invited struct {
		model.AdminUser
		Token string `json:"invitation_token"`
	}
	if rec.Code!=201 || json.NewDecoder(rec.Body).Decode(&invited)!=nil || invited.Token=="" {t.Fatal("invitation creation failed")}
	start:=make(chan struct{})
	statuses:=make(chan int,16)
	var group sync.WaitGroup
	for i:=0;i<16;i++ {
		group.Add(1)
		h:=&handler.AdminInvitationHandler{DB:writer}
		if i%2==0 {h.DB=reader}
		go func(){
			defer group.Done()
			<-start
			w:=httptest.NewRecorder()
			h.ServeHTTP(w,httptest.NewRequest("POST","/admin-users/accept",strings.NewReader(fmt.Sprintf(`{"token":%q}`,invited.Token))))
			statuses<-w.Code
		}()
	}
	close(start)
	group.Wait()
	close(statuses)
	success:=0
	for status:=range statuses {
		switch status {case 200:success++;case 401:default:t.Fatalf("unexpected status %d",status)}
	}
	if success!=1 {t.Fatalf("successful invitation consumptions=%d",success)}
	var stored model.AdminUser
	if err:=writer.First(&stored,"id = ?",invited.ID).Error;err!=nil {t.Fatal(err)}
	if stored.Status!="active"||stored.InviteTokenHash!=""||stored.InviteExpiresAt!=0 {t.Fatal("consumed invitation was not cleared")}
}

func TestAdminInvitationChangesInvalidateOldToken(t *testing.T) {
	writer,reader:=adminLifecycleDB(t)
	users:=&handler.AdminUsersHandler{DB:writer}
	accept:=&handler.AdminInvitationHandler{DB:reader}
	type response struct {
		model.AdminUser
		Token string `json:"invitation_token"`
	}
	call:=func(method,path,body string,want int) response {
		t.Helper()
		w:=httptest.NewRecorder()
		users.ServeHTTP(w,httptest.NewRequest(method,path,strings.NewReader(body)))
		if w.Code!=want {t.Fatalf("%s status %d want %d",method,w.Code,want)}
		var out response
		if want==200||want==201 {if err:=json.NewDecoder(w.Body).Decode(&out);err!=nil{t.Fatal(err)}}
		return out
	}
	check:=func(token string,want int){
		t.Helper()
		w:=httptest.NewRecorder()
		accept.ServeHTTP(w,httptest.NewRequest("POST","/admin-users/accept",strings.NewReader(fmt.Sprintf(`{"token":%q}`,token))))
		if w.Code!=want {t.Fatalf("accept status %d want %d",w.Code,want)}
	}
	old:=call("POST","/admin-users",`{"email":"old@example.test","role":"viewer"}`,201)
	if old.Token=="" {t.Fatal("missing invitation")}
	next:=call("PUT","/admin-users/"+old.ID,`{"email":"new@example.test","role":"admin","status":"invited"}`,200)
	if next.Token==""||next.Token==old.Token {t.Fatal("modified identity did not issue a replacement invitation")}
	check(old.Token,401)
	call("PUT","/admin-users/"+old.ID,`{"email":"new@example.test","role":"admin","status":"suspended"}`,200)
	check(next.Token,401)
	fresh:=call("PUT","/admin-users/"+old.ID,`{"email":"new@example.test","role":"admin","status":"invited"}`,200)
	if fresh.Token==""||fresh.Token==next.Token {t.Fatal("reinvitation did not rotate token")}
	check(next.Token,401)
	check(fresh.Token,200)
	check(fresh.Token,401)
}
