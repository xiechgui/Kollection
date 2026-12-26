package main

import (
 "archive/zip"
 "bytes"
 "context"
 "crypto/sha256"
 "database/sql"
 "embed"
 "encoding/json"
 "fmt"
 "io"
 "io/fs"
 "net/http"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "slices"
 "strings"
 "syscall"
 "time"
 "unicode/utf8"
)

//go:embed plugin-kit
var extensionKit embed.FS

const extensionDDL = `CREATE TABLE IF NOT EXISTS extension_grants(
 id TEXT PRIMARY KEY,digest TEXT NOT NULL)`

type Manifest struct {
 Permissions []string `json:"permissions,omitempty"`
 Menu string `json:"menu,omitempty"`
 MatchTag string `json:"matchTag,omitempty"`
 API int `json:"apiVersion"`
 ID string `json:"id"`
 Name string `json:"name"`
 Version string `json:"version"`
 Description string `json:"description,omitempty"`
 Engine string `json:"engine"`
 Actions []string `json:"actions"`
 Read []string `json:"read"`
 TimeoutMS int `json:"timeoutMs,omitempty"`
 Rules []MatchRule `json:"rules,omitempty"`
}

type MatchRule struct {
 Input string `json:"input"`
 Pattern string `json:"pattern"`
 Suggest Proposal `json:"suggest"`
}
type SuggestedField struct {
 Name string `json:"name"`
 Kind string `json:"kind"`
 Value string `json:"value"`
}
type SuggestedLink struct {
 Role string `json:"role"`
 Target string `json:"targetTitle"`
 Fields []SuggestedField `json:"fields,omitempty"`
}
type Proposal struct {
 Title string `json:"title,omitempty"`
 Tags []string `json:"tags,omitempty"`
 Fields []SuggestedField `json:"fields,omitempty"`
 Links []SuggestedLink `json:"links,omitempty"`
}
type ExtensionResponse struct {
 API int `json:"apiVersion"`
 Suggest *Proposal `json:"suggest"`
}
type ExtensionRequest struct {
 API int `json:"apiVersion"`
 Action string `json:"action"`
 Item map[string]any `json:"item"`
}
type ExtensionInfo struct {
 Manifest
 Digest string `json:"digest"`
 Enabled bool `json:"enabled"`
 Problem string `json:"problem,omitempty"`
}
type extension struct {
 ExtensionInfo
 dir,tool string
 script []byte
}
type extensionJob struct {
 token,id string
 db *sql.DB
 cancel context.CancelFunc
}

var extensionID=regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`)
var extensionVersion=regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([+-][a-zA-Z0-9.-]+)?$`)

func strictJSON(b []byte,dst any)error{
 if !utf8.Valid(b){return invalid}
 d:=json.NewDecoder(bytes.NewReader(b))
 d.DisallowUnknownFields()
 if err:=d.Decode(dst);err!=nil{return invalid}
 if d.Decode(new(any))!=io.EOF{return invalid}
 return nil
}

func extensionRoot()string{
 if s:=os.Getenv("KOLLECTION_PLUGIN_DIR");s!=""{return s}
 exe,e:=os.Executable();if e!=nil{return ""}
 return filepath.Join(filepath.Dir(exe),"plugins")
}
func extensionFile(name string,limit int64)([]byte,error){
 if skip,e:=reparse(name);e!=nil||skip{return nil,invalid}
 f,e:=os.Open(name);if e!=nil{return nil,e};defer f.Close()
 st,e:=f.Stat();if e!=nil||!st.Mode().IsRegular(){return nil,invalid}
 return limited(f,limit)
}

func validManifest(m Manifest)bool{
 if m.API==2{
  if m.Engine!="python"||len(m.Actions)!=1||m.Actions[0]!="collection.run"||len(m.Permissions)==0||len(m.Menu)>120||m.MatchTag!=""&&!validPath(m.MatchTag){return false}
  seen:=map[string]bool{}
  for _,k:=range m.Permissions{
   if seen[k]||!slices.Contains([]string{"items.read","items.create","items.update","relations.write","downloads.create","network.request","events.subscribe"},k){return false}
   seen[k]=true
  }
 }else if m.API!=1||len(m.Permissions)!=0||m.Menu!=""||m.MatchTag!=""{return false}
 if m.Read==nil||!extensionID.MatchString(m.ID)||!extensionVersion.MatchString(m.Version)||len(m.Version)>64||
  strings.TrimSpace(m.Name)==""||len(m.Name)>120||len(m.Description)>900||len(m.Actions)==0||len(m.Actions)>2||
  len(m.Read)>32||m.TimeoutMS<0||m.TimeoutMS>15000{return false}
 seen:=map[string]bool{}
 for _,a:=range m.Actions{
  if seen[a]||m.API==1&&(a!="item.enrich"&&a!="import.inspect"){return false}
  seen[a]=true
 }
 for _,k:=range m.Read{
  if seen[k]{return false};seen[k]=true
  if k=="title"||k=="source"||k=="tags"{continue}
  name,ok:=strings.CutPrefix(k,"field:")
  if !ok||strings.TrimSpace(name)==""||len(name)>160||name=="来源链接"||managedOwner(name)!=""{return false}
 }
 if m.Engine=="python"{return len(m.Rules)==0}
 if m.Engine!="rules"||len(m.Rules)==0||len(m.Rules)>16{return false}
 for _,rule:=range m.Rules{
  if !slices.Contains(m.Read,rule.Input)||rule.Input=="tags"||len(rule.Pattern)==0||len(rule.Pattern)>512{return false}
  if _,e:=regexp.Compile(rule.Pattern);e!=nil{return false}
 }
 return true
}

func loadExtension(id string)extension{
 fail:=func(reason string)extension{return extension{ExtensionInfo:ExtensionInfo{Manifest:Manifest{ID:id,Name:id},Problem:reason}}}
 if !extensionID.MatchString(id){return fail("无效标识")}
 var raw []byte;var e error
 root:=extensionRoot()
 dir:=filepath.Join(root,id)
 if id=="builtin-labels"{
  raw,e=extensionKit.ReadFile("plugin-kit/builtin-labels/plugin.json")
 }else{
  if !filepath.IsAbs(root){return fail("插件目录需要绝对路径")}
  for _,d:=range []string{root,dir}{
   if skip,err:=reparse(d);err!=nil||skip{return fail("目录不可用或为重解析点")}
  }
  raw,e=extensionFile(filepath.Join(dir,"plugin.json"),32768)
 }
 if e!=nil{return fail("无法读取 plugin.json 或超过 32 KiB")}
 var m Manifest
 if strictJSON(raw,&m)!=nil||m.ID!=id||!validManifest(m){return fail("请检查接口版本、标识、权限和规则")}
 x:=extension{ExtensionInfo:ExtensionInfo{Manifest:m},dir:dir}
 if m.Engine=="python"{
  x.tool=os.Getenv("KOLLECTION_PYTHON")
  x.script,e=extensionFile(filepath.Join(dir,"main.py"),256<<10)
  if e!=nil||!utf8.Valid(x.script){return fail("需要 UTF-8 的 main.py，最大 256 KiB")}
  if st,err:=os.Stat(x.tool);!filepath.IsAbs(x.tool)||err!=nil||!st.Mode().IsRegular(){x.Problem="请设置 KOLLECTION_PYTHON 为 python.exe 完整路径"}
 }
 sum:=sha256.New()
 for _,b:=range [][]byte{raw,[]byte(x.tool),x.script}{
  fmt.Fprintf(sum,"%d:",len(b));sum.Write(b)
 }
 x.Digest=fmt.Sprintf("%x",sum.Sum(nil))
 return x
}

func granted(db *sql.DB,x extension)bool{
 var digest string
 return x.Problem==""&&x.Digest!=""&&db.QueryRow("SELECT digest FROM extension_grants WHERE id=?",x.ID).Scan(&digest)==nil&&digest==x.Digest
}
func extensions(db *sql.DB)[]ExtensionInfo{
 ids:=[]string{"builtin-labels"}
 root:=extensionRoot()
 if filepath.IsAbs(root){
  if entries,err:=os.ReadDir(root);err==nil{
   for _,entry:=range entries{
    id:=entry.Name()
    if entry.IsDir()&&extensionID.MatchString(id)&&id!="builtin-labels"{ids=append(ids,id)}
   }
  }
 }
 out:=[]ExtensionInfo{}
 for _,id:=range ids{
  x:=loadExtension(id)
  x.Enabled=granted(db,x)
  x.Rules=nil
  out=append(out,x.ExtensionInfo)
 }
 return out
}

// Never marshal Item directly. A plugin receives only its declared inputs.
func project(m Manifest,action string,item Item,source string)(ExtensionRequest,error){
 in:=ExtensionRequest{m.API,action,map[string]any{}}
 if !slices.Contains(m.Actions,action){return in,invalid}
 selected:=map[string][]string{}
 for _,key:=range m.Read{
  switch key{
  case "title":in.Item["title"]=item.Title
  case "tags":
   a,e:=tags(item.Tags);if e!=nil{return in,e};in.Item["tags"]=a
  case "source":
   href:=""
   if source!=""{
    u,e:=url.Parse(source)
    if e!=nil||u.User!=nil||u.Hostname()==""||(u.Scheme!="https"&&u.Scheme!="http"){return in,invalid}
    u.RawQuery="";u.ForceQuery=false;u.Fragment="";href=u.String()
   }
   in.Item["source"]=href
  default:
   name:=strings.TrimPrefix(key,"field:")
   selected[name]=[]string{}
   for _,f:=range item.Fields{if f.Name==name{selected[name]=append(selected[name],f.Value)}}
  }
 }
 if len(selected)>0{in.Item["fields"]=selected}
 b,e:=json.Marshal(in);if e!=nil||len(b)>64<<10{return in,invalid}
 return in,nil
}

func applyMatch(r MatchRule,in ExtensionRequest)(*Proposal,bool){
 v,_:=in.Item[r.Input].(string)
 if name,ok:=strings.CutPrefix(r.Input,"field:");ok{
  fields,_:=in.Item["fields"].(map[string][]string)
  if len(fields[name])==0{return nil,false};v=fields[name][0]
 }
 re:=regexp.MustCompile(r.Pattern)
 match:=re.FindStringSubmatchIndex(v);if match==nil{return nil,false}
 // Limit amplification from repeated capture references before expansion.
 budget:=131072
 expand:=func(s string)string{
  budget-=len(s)+strings.Count(s,"$")*len(v)
  if budget<0{return ""}
  if len(s)>4096||strings.Count(s,"$")>16{return ""}
  return string(re.ExpandString(nil,s,v,match))
 }
 p:=r.Suggest
 p.Title=expand(p.Title)
 for n,t:=range p.Tags{p.Tags[n]=expand(t)}
 for n,f:=range p.Fields{p.Fields[n].Value=expand(f.Value)}
 for n,l:=range p.Links{
  p.Links[n].Target=expand(l.Target)
  for j,f:=range l.Fields{p.Links[n].Fields[j].Value=expand(f.Value)}
 }
 if budget<0{return nil,true}
 return &p,true
}

func runExtension(ctx context.Context,x extension,in ExtensionRequest)(*Proposal,string){
 if x.Engine=="rules"{
  for _,r:=range x.Rules{
   if p,ok:=applyMatch(r,in);ok{if p==nil{return nil,"invalid_response"};return p,""}
  }
  return &Proposal{},""
 }
 // Execute exactly the bytes approved by the user, not a second path lookup.
 const boot=`import sys,json,io
a=json.load(sys.stdin)
sys.stdin=io.StringIO(json.dumps(a["request"],ensure_ascii=False))
exec(compile(a["script"],"main.py","exec"),{"__name__":"__main__","__file__":"main.py"})`
 data,_:=json.Marshal(map[string]any{"request":in,"script":string(x.script)})
 cmd:=exec.CommandContext(ctx,x.tool,"-I","-B","-X","utf8","-c",boot)
 cmd.Dir=x.dir
 cmd.Env=[]string{"SystemRoot="+os.Getenv("SystemRoot"),"TEMP="+os.TempDir(),"TMP="+os.TempDir()}
 cmd.SysProcAttr=&syscall.SysProcAttr{HideWindow:true}
 cmd.Stdin=bytes.NewReader(data);cmd.WaitDelay=time.Second
 var buf bounded;cmd.Stdout=&buf
 e:=cmd.Run()
 if ctx.Err()!=nil{return nil,"timeout_or_cancel"}
 if e!=nil{return nil,"execution_failed"}
 var out ExtensionResponse
 if strictJSON(buf.data.Bytes(),&out)!=nil||out.API!=1||out.Suggest==nil{return nil,"invalid_response"}
 return out.Suggest,""
}

func sendKit(w http.ResponseWriter){
 w.Header().Set("Content-Type","application/zip")
 w.Header().Set("Content-Disposition",`attachment; filename="Kollection-plugin-kit-v2.zip"`)
 z:=zip.NewWriter(w)
 defer z.Close()
 fs.WalkDir(extensionKit,"plugin-kit",func(path string,d fs.DirEntry,e error)error{
  if e!=nil||d.IsDir(){return e}
  b,err:=extensionKit.ReadFile(path);if err!=nil{return err}
  f,err:=z.Create(strings.TrimPrefix(path,"plugin-kit/"));if err!=nil{return err}
  _,err=f.Write(b);return err
 })
}
