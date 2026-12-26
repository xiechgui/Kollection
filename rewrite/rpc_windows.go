package main

import (
 "bufio"
 "context"
 "encoding/json"
 "fmt"
 "io"
 "os"
 "os/exec"
 "slices"
 "syscall"
)

type rpcArgs struct{
 URL,Title,Role,Media string
 Identities []WebID
 Identity *WebID
 Suggest Proposal
 Done,Total int
}
type rpcCall struct{JSONRPC string;ID int;Method string;Params rpcArgs;Result bool}

func (l *Library) discover(ctx context.Context,j *flight,h Harvest,x extension)([]Harvest,error){
 l.Lock()
 if l.running!=j{l.Unlock();return nil,invalid}
 i,e:=harvestItem(j.db,h.Root)
 l.Unlock()
 if e!=nil||i.Rev!=h.Rev||x.API!=2||!matchesPlugin(i,x.MatchTag){return nil,invalid}
 src:=""
 for _,f:=range i.Fields{if f.Name=="来源链接"{src=f.Value}}
 in,e:=project(x.Manifest,"collection.run",i,src);if e!=nil{return nil,e}
 sdk,e:=extensionKit.ReadFile("plugin-kit/kollection.py");if e!=nil{return nil,e}
 cmd:=exec.CommandContext(ctx,x.tool,"-I","-B","-X","utf8","-c",string(sdk)+"\nserve()")
 cmd.SysProcAttr=&syscall.SysProcAttr{HideWindow:true}
 cmd.Dir=x.dir;cmd.Env=[]string{"SystemRoot="+os.Getenv("SystemRoot"),"TEMP="+os.TempDir(),"TMP="+os.TempDir()}
 stdin,e:=cmd.StdinPipe();if e!=nil{return nil,e}
 stdout,e:=cmd.StdoutPipe();if e!=nil{return nil,e}
 if e=cmd.Start();e!=nil{return nil,e}
 stop:=context.AfterFunc(ctx,func(){stdin.Close();stdout.Close()});defer stop()
 waited:=false
 defer func(){if !waited{cmd.Process.Kill();cmd.Wait()}}()
 enc:=json.NewEncoder(stdin)
 if enc.Encode(map[string]any{"jsonrpc":"2.0","method":"run","id":0,"params":in.Item,"script":string(x.script)})!=nil{return nil,invalid}
 scanner:=bufio.NewScanner(io.LimitReader(stdout,4<<20))
 allowed:=func(k string)bool{return slices.Contains(x.Permissions,k)}
 var plan []Harvest
 updated:=false
 next:=1;requests:=0
 for scanner.Scan(){
  var msg rpcCall
  if strictJSON(scanner.Bytes(),&msg)!=nil||msg.JSONRPC!="2.0"{return nil,invalid}
  if msg.ID==0&&msg.Result&&msg.Method==""{
   stdin.Close()
   if scanner.Scan()||scanner.Err()!=nil{return nil,invalid}
   waited=true
   if cmd.Wait()!=nil||ctx.Err()!=nil{return nil,invalid}
   return plan,nil
  }
  if msg.ID!=next||next>2000||msg.Method!="progress"&&!allowed(msg.Method){return nil,invalid}
  next++
  a:=msg.Params;var result any=true
  switch msg.Method{
  case "network.request":
   requests++;if requests>12{return nil,invalid}
   data,err:=publicGet(ctx,a.URL,1<<20);if err!=nil{return nil,err};result=string(data)
  case "items.read","progress":
   l.Lock()
   if l.running!=j{l.Unlock();return nil,invalid}
   if msg.Method=="progress"{
    if a.Done<0||a.Total<a.Done{l.Unlock();return nil,invalid}
    _,e=j.db.Exec("UPDATE harvest SET info=? WHERE id=?",fmt.Sprintf("%d / %d",a.Done,a.Total),j.id)
   }else{
    var hit WebHit
    if a.Identity!=nil{
     if !a.Identity.valid(){l.Unlock();return nil,invalid}
     hit,e=lookupID(j.db,*a.Identity)
    }else{hit,e=findWeb(j.db,a.URL)}
    result=map[string]bool{"exists":hit.ID!=0,"trash":hit.Trashed}
   }
   l.Unlock();if e!=nil{return nil,e}
  case "items.create","items.update":
   if len(plan)>=500||len(a.Identities)>32||(a.Role!=""||len(a.Suggest.Links)>0)&&!allowed("relations.write")||a.Media!=""&&!allowed("downloads.create"){return nil,invalid}
   for _,key:=range a.Identities{if !key.valid(){return nil,invalid}}
   child:=Harvest{Plugin:x.ID,Digest:x.Digest,Root:h.Root,Batch:j.id,URL:a.URL,Title:a.Title,Role:a.Role,Suggest:a.Suggest,External:a.Identities}
   if msg.Method=="items.update"{
    if updated||a.Role!=""||a.Media!=""||a.URL!=""{return nil,invalid}
    updated=true;child.Update=true;child.Title=i.Title;child.Rev=i.Rev
   }else if a.Media!=""&&h.Download{child.Media=a.Media}
   plan=append(plan,child)
  default:return nil,invalid
  }
  if enc.Encode(map[string]any{"jsonrpc":"2.0","id":msg.ID,"result":result})!=nil{return nil,invalid}
 }
 return nil,invalid
}
