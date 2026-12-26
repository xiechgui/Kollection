package main

import("testing";"net/http";"net/http/httptest";"strings";"time";"encoding/json";"os";"path/filepath";"os/exec")
func TestLANAndTrash(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 local,e:=l.unlock("secret-demo-vault",true);if e!=nil{t.Fatal(e)};defer l.lock(local)
 pass:="example-only-24680"
 h:=lanHandler("192.168.10.20:8443",pass,http.HandlerFunc(l.api))
 call:=func(op,pw,token string,status int)string{
  data,_:=json.Marshal(Request{Op:op,Password:"secret-demo-vault"})
  r:=httptest.NewRequest("POST","https://192.168.10.20:8443/api",strings.NewReader(string(data)))
  r.RemoteAddr="192.168.10.31:38900";r.Header.Set("Content-Type","application/json");r.Header.Set("Origin","https://"+r.Host)
  r.Header.Set("X-Session",token);r.SetBasicAuth("kollection",pw)
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=status{t.Fatalf("%s got %d want %d",op,w.Code,status)}
  return w.Body.String()
 }
 call("list","wrong","",401);call("list",pass,local,403);call("scan",pass,"",403)
 mobile,e:=l.unlock("secret-demo-vault",false);if e!=nil{t.Fatal(e)}
 session:=l.sessions[mobile];session.lan=true;l.sessions[mobile]=session
 call("list",pass,"plain",403)
 if mobile==""||mobile==local{t.Fatal("session separation")}
 call("list",pass,mobile,200);call("edit",pass,mobile,403);call("lock",pass,mobile,204)
 if _,ok:=l.sessions[local];!ok{t.Fatal("local logout")}
 db:=l.sessions[local].db
 if e=save(db,Item{Title:"Recycle"});e!=nil{t.Fatal(e)}
 if e=recycle(db,Item{ID:1,Rev:1},true);e!=nil{t.Fatal(e)}
 var out Result;if e=collect(db,true,Request{},&out);e!=nil||out.Total!=0{t.Fatal(e)}
 if save(db,Item{ID:1,Rev:2,Title:"Hidden edit"})==nil{t.Fatal("edited recycled item")}
 if save(db,Item{Title:"Bad reference",Links:[]Link{{Role:"test",Target:1}}})==nil{t.Fatal("linked recycled item")}
 if recycle(db,Item{ID:1,Rev:1},false)==nil{t.Fatal("stale undo")}
 if e=recycle(db,Item{ID:1,Rev:2},false);e!=nil{t.Fatal(e)}
 if e=collect(db,true,Request{},&out);e!=nil||out.Total!=1{t.Fatal(e)}
}
func TestPythonReload(t *testing.T){
 exe,e:=exec.LookPath("python.exe");if e!=nil{t.Skip("Python unavailable")}
 dir:=t.TempDir();t.Setenv("KOLLECTION_PYTHON",exe);t.Setenv("KOLLECTION_PY_DIR",dir)
 for _,v:=range []string{"First","Second"}{
  if e=os.WriteFile(filepath.Join(dir,"demo.py"),[]byte("import json,sys\nprint(json.dumps({'title':'"+v+" '+json.load(sys.stdin)['code']}))"),0600);e!=nil{t.Fatal(e)}
  b,e:=pythonSource("py:demo","TEST-999")
  if e!=nil||!strings.Contains(string(b),v+" TEST-999"){t.Fatal(e)}
 }
}
func TestPluginOutputLimit(t *testing.T){
 var b bounded
 if _,e:=b.Write([]byte("ok"));e!=nil{t.Fatal(e)}
 if _,e:=b.Write(make([]byte,524288));e==nil||b.data.Len()!=2{t.Fatal("output limit")}
}
func TestLargeVault(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 token,e:=l.unlock("sample-only-demo",true);if e!=nil{t.Fatal(e)};defer l.lock(token)
 db:=l.sessions[token].db
 if _,e=db.Exec(`WITH RECURSIVE seq(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM seq WHERE x<100000) INSERT INTO items(id,title,tags,note) SELECT x,printf('DEMO-%06d',x),'影片','' FROM seq;
INSERT INTO membership SELECT id,'影片' FROM items;
INSERT INTO fields SELECT id,'片商','文本',printf('Studio%d',id%20) FROM items;
INSERT INTO roots VALUES('X',0);
INSERT INTO videos SELECT title||'.mp4','X',id,1024,1,0 FROM items;`);e!=nil{t.Fatal(e)}
 for _,q:=range []string{"","DEMO-099999"}{
  var out Result;start:=time.Now()
  if e=collect(db,true,Request{Query:q},&out);e!=nil{t.Fatal(e)}
  t.Logf("PERF 100k encrypted matches=%d rows=%d elapsed=%s",out.Total,len(out.Items),time.Since(start))
  if q==""&&out.Total!=100000||q!=""&&out.Total!=1{t.Fatal(out.Total)}
 }
}
