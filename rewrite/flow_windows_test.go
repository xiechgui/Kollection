package main

import (
 "bytes"
 "context"
 "encoding/json"
 "net/http/httptest"
 "net/netip"
 "os"
 "os/exec"
 "path/filepath"
 "testing"
 "time"
)

func TestBridgePublicOnly(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 send:=func(origin,token,body string,status int)map[string]any{
  t.Helper()
  req:=httptest.NewRequest("POST","http://localhost/capture",bytes.NewBufferString(body))
  req.Header.Set("Content-Type","application/json")
  req.Header.Set("Origin",origin);req.Header.Set("Authorization","Bearer "+token)
  w:=httptest.NewRecorder();l.capture(w,req)
  if w.Code!=status{t.Fatalf("capture status %d expected %d",w.Code,status)}
  var out map[string]any;json.Unmarshal(w.Body.Bytes(),&out);return out
 }
 extCall(t,l,"",Request{Op:"pairing",Public:true,Kind:"start"},200)
 data:=`{"Op":"pair","Code":"`+l.bridge.code+`"}`
 origin:="moz-extension://sample"
 send("https://example.org","",data,403)
 token:=send(origin,"",data,200)["token"].(string)
 send(origin,"",data,403)
 body:=`{"Op":"save","Title":"sample","URL":"https://example.org/demo"}`
 send("chrome-extension://other",token,body,403)
 if send(origin,token,body,200)["saved"]!=true||send(origin,token,body,200)["exists"]!=true{t.Fatal("duplicate")}
 extCall(t,l,"",Request{Op:"pairing",Public:true,Kind:"off"},200)
 send(origin,token,body,403)
 for _,raw:=range []string{"127.0.0.1","::1","169.254.169.254","::ffff:192.168.1.1","100.64.1.1","fc00::1"}{
  if safePublic(netip.MustParseAddr(raw)){t.Fatal(raw)}
 }
}
func TestFlowRoundTrip(t *testing.T){
 tool,e:=exec.LookPath("python.exe");if e!=nil{t.Skip("Python missing")}
 root:=t.TempDir();t.Setenv("KOLLECTION_PYTHON",tool);t.Setenv("KOLLECTION_PLUGIN_DIR",root)
 dir:=filepath.Join(root,"sample-series");if os.Mkdir(dir,0700)!=nil{t.Fatal("directory")}
 for _,n:=range []string{"plugin.json","main.py"}{
  b,err:=extensionKit.ReadFile("plugin-kit/sample-series/"+n)
  if err!=nil||os.WriteFile(filepath.Join(dir,n),b,0600)!=nil{t.Fatal(n)}
 }
 x:=loadExtension("sample-series");if x.Problem!=""{t.Fatal(x.Problem)}
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 r:=Request{Op:"extensionEnable",Provider:x.ID,Public:true,Key:x.Digest,Replace:true}
 extCall(t,l,"",r,200)
 r.Op="flows";r.Kind="listen";extCall(t,l,"",r,200)
 if e=save(l.public,Item{Title:"demo",Tags:"系列"});e!=nil{t.Fatal(e)}
 r.Kind="pause";r.Focus=1;extCall(t,l,"",r,200)
 l.pollHarvest();if l.running!=nil{t.Fatal("pause")}
 r.Kind="resume";extCall(t,l,"",r,200)
 drain:=func(){
  limit:=time.Now().Add(20*time.Second)
  for time.Now().Before(limit){
   l.pollHarvest()
   l.Lock();busy:=l.running!=nil;l.Unlock()
   if !busy{
    var n int
    if e=l.public.QueryRow("SELECT count(*) FROM harvest WHERE state!='已完成'").Scan(&n);e!=nil{t.Fatal(e)}
    if n==0{return}
    if rows,err:=harvestList(l.public);err==nil{for _,row:=range rows{if row.State=="失败"||row.State=="已暂停"{t.Fatal(rows)}}}
   }
   time.Sleep(15*time.Millisecond)
  }
  t.Fatal("queue timeout")
 }
 drain()
 for q,want:=range map[string]int{"SELECT count(*) FROM items":3,"SELECT count(*) FROM links WHERE role='所属系列' AND target=1":2,"SELECT count(*) FROM fields WHERE name='示例来源'":1}{
  var n int;if e=l.public.QueryRow(q).Scan(&n);e!=nil||n!=want{t.Fatal(q,n,e)}
 }
 var links int
 if e=l.public.QueryRow("SELECT count(*) FROM fields WHERE name='来源链接'").Scan(&links);e!=nil||links!=0{t.Fatal("site-independent sample",links,e)}
 r.Kind="run";r.Item.Rev=2;extCall(t,l,"",r,200);drain()
 var n int
 if l.public.QueryRow("SELECT count(*) FROM items").Scan(&n)!=nil||n!=3{t.Fatal("not idempotent",n)}
 x.Permissions=[]string{"items.read"}
 plan,e:=l.discoverForTest(x)
 if e==nil||len(plan)!=0{t.Fatal("write without grant")}
}
func(l *Library) discoverForTest(x extension)([]Harvest,error){
 j:=&flight{db:l.public,id:9};l.running=j;defer func(){l.running=nil}()
 return l.discover(context.Background(),j,Harvest{Root:1,Rev:2},x)
}
