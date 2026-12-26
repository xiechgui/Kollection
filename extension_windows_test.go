package main

import (
 "archive/zip"
 "bytes"
 "context"
 "encoding/json"
 "net/http/httptest"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func extCall(t *testing.T,l *Library,token string,r Request,status int)[]byte{
 t.Helper()
 b,_:=json.Marshal(r)
 req:=httptest.NewRequest("POST","http://localhost/api",bytes.NewReader(b))
 req.Header.Set("Origin","http://localhost");req.Header.Set("Content-Type","application/json")
 req.Header.Set("X-Session",token)
 w:=httptest.NewRecorder();l.api(w,req)
 if w.Code!=status{t.Fatalf("%s status %d want %d: %.180s",r.Op,w.Code,status,w.Body.String())}
 return w.Body.Bytes()
}
func TestExtensionFlow(t *testing.T){
 t.Setenv("KOLLECTION_PLUGIN_DIR",t.TempDir())
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 token,e:=l.unlock("sample-credential-14",true);if e!=nil{t.Fatal(e)};defer l.lock(token)
 x:=loadExtension("builtin-labels")
 if x.Problem!=""||x.Digest==""{t.Fatal(x.Problem)}
 enable:=Request{Op:"extensionEnable",Replace:true,Provider:x.ID,Key:x.Digest}
 r:=Request{Op:"extensionRun",Provider:x.ID,Key:x.Digest,Kind:"item.enrich",Item:Item{Title:"[音乐] 夜空"}}
 extCall(t,l,"plain",r,409)
 extCall(t,l,"plain",enable,200)
 var p Preview
 if json.Unmarshal(extCall(t,l,"plain",r,200),&p)!=nil||len(p.Tags)!=1||p.Tags[0]!="主题/音乐"||len(p.Fields)!=1{t.Fatal(p)}
 var n int
 if l.public.QueryRow("SELECT count(*) FROM items").Scan(&n)!=nil||n!=0{t.Fatal("wrote before approval")}
 
 extCall(t,l,"",r,403);extCall(t,l,token,r,409)
 extCall(t,l,token,enable,200)
 r.Kind="import.inspect";extCall(t,l,token,r,200)
 other,e:=l.unlock("sample-credential-14",false);if e!=nil{t.Fatal(e)};defer l.lock(other)
 watching:=func(session string)context.Context{
  db:=l.public;if session!=""{db=l.sessions[session].db}
  ctx,cancel:=context.WithCancel(context.Background());t.Cleanup(cancel)
  l.extensionJobs[&extensionJob{session,x.ID,db,cancel}]=true
  return ctx
 }
 private:=watching(other)
 isolated,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer isolated.public.Close()
 public,cancel:=context.WithCancel(context.Background());defer cancel()
 isolated.extensionJobs=map[*extensionJob]bool{&extensionJob{"plain",x.ID,isolated.public,cancel}:true}
 enable.Replace=false;extCall(t,l,token,enable,200);extCall(t,l,token,r,409)
 if private.Err()==nil||public.Err()!=nil{t.Fatal("revoke must stop only jobs in the same library")}
 current,another:=watching(token),watching(other)
 extCall(t,l,token,Request{Op:"lock"},204)
 if current.Err()==nil||another.Err()!=nil||public.Err()!=nil{t.Fatal("lock must cancel only the current session")}
 if !granted(l.public,x){t.Fatal("scope leak")}
 w:=httptest.NewRecorder();sendKit(w);z,e:=zip.NewReader(bytes.NewReader(w.Body.Bytes()),int64(w.Body.Len()))
 if e!=nil||len(z.File)<6{t.Fatal("invalid kit",e)}
}

func TestExtensionContract(t *testing.T){
 x:=loadExtension("builtin-labels")
 i:=Item{Title:"draft",Note:"secret",Tags:"私有",Fields:[]Field{{"编号","文本","K-52"},{"敏感","文本","secret"}}}
 x.Read=[]string{"title","source","field:编号"}
 in,e:=project(x.Manifest,"item.enrich",i,"https://example.org/a?token=secret#secret")
 b,_:=json.Marshal(in)
 if e!=nil||strings.Contains(string(b),"secret")||strings.Contains(string(b),"私有")||!strings.Contains(string(b),"K-52"){t.Fatal("projection",e)}
 if _,e=project(x.Manifest,"unknown",i,"");e==nil{t.Fatal("action")}
 var out ExtensionResponse
 for _,s:=range []string{`{"apiVersion":1,"suggest":{},"delete":true}`,`{"apiVersion":1,"suggest":{"fields":[{"name":"a","value":1}]}}`,`{}{}`}{
  if strictJSON([]byte(s),&out)==nil{t.Fatal("unexpected shape")}
 }
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 if e=save(db,Item{Title:"Alex",Tags:"人物/演员"});e!=nil{t.Fatal(e)}
 i.Tags="电影"
 v:=Proposal{Fields:[]SuggestedField{{"电影类型","文本","科幻"},{"电影类型","文本","喜剧"},{"编号","文本","overwrite"}},Links:[]SuggestedLink{{"演员","Alex",[]SuggestedField{{"番位","数字","1"}}}}}
 got,e:=previewExtension(db,"item.enrich",i,&v)
 if e!=nil||len(got.Fields)!=2||len(got.Links)!=1||got.Skipped!=1||got.Links[0].Target!=1{t.Fatal(got,e)}
 if _,e=previewExtension(db,"import.inspect",i,&v);e==nil{t.Fatal("unexpected import link")}
 v.Fields[0]=SuggestedField{"星标","布尔","是"}
 if _,e=previewExtension(db,"item.enrich",i,&v);e==nil{t.Fatal("managed field")}
}

func TestExtensionPython(t *testing.T){
 tool,e:=exec.LookPath("python.exe");if e!=nil{t.Skip("Python not installed")}
 root:=t.TempDir();t.Setenv("KOLLECTION_PYTHON",tool);t.Setenv("KOLLECTION_PLUGIN_DIR",root)
 dir:=filepath.Join(root,"site-helper");if e=os.Mkdir(dir,0700);e!=nil{t.Fatal(e)}
 for _,name:=range []string{"plugin.json","main.py"}{
  data,err:=extensionKit.ReadFile("plugin-kit/site-helper/"+name);if err!=nil{t.Fatal(err)}
  if e=os.WriteFile(filepath.Join(dir,name),data,0600);e!=nil{t.Fatal(e)}
 }
 x:=loadExtension("site-helper");if x.Problem!=""{t.Fatal(x.Problem)}
 in,e:=project(x.Manifest,"import.inspect",Item{},"https://example.org/test?token=private");if e!=nil{t.Fatal(e)}
 ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
 p,code:=runExtension(ctx,x,in)
 if code!=""||len(p.Fields)!=1||p.Fields[0].Value!="example.org"{t.Fatal(code)}
 if e=os.WriteFile(filepath.Join(dir,"main.py"),[]byte("import time;time.sleep(10)"),0600);e!=nil{t.Fatal(e)}
 changed:=loadExtension("site-helper")
 if changed.Digest==x.Digest{t.Fatal("stale digest")}
 short,stop:=context.WithTimeout(ctx,200*time.Millisecond);defer stop()
 if _,code=runExtension(short,changed,in);code!="timeout_or_cancel"{t.Fatal(code)}
}
