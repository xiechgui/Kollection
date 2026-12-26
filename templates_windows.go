package main

import (
 "database/sql"
 "encoding/json"
 "strings"
)

type Presentation struct{
 Name, Layout string
 Roles []string
}
type Blueprint struct{
 Presentation
 ID,Rev int64
 Tags string
 Fields []Field
}
func validDisplay(p Presentation)bool{
 if strings.TrimSpace(p.Name)==""||len(p.Name)>120||len(p.Roles)>24{return false}
 if p.Layout!="标准"&&p.Layout!="正文"&&p.Layout!="图集"{return false}
 seen:=map[string]bool{}
 for _,r:=range p.Roles{
  if strings.TrimSpace(r)==""||len(r)>100||seen[r]{return false}
  seen[r]=true
 }
 return true
}
func writeDisplay(tx *sql.Tx,i Item)error{
 if i.Display==nil{
  _,err:=tx.Exec("DELETE FROM presentation WHERE item=?",i.ID)
  return err
 }
 if !validDisplay(*i.Display){return invalid}
 body,err:=json.Marshal(i.Display);if err!=nil{return err}
 _,err=tx.Exec("INSERT OR REPLACE INTO presentation VALUES(?,?)",i.ID,string(body))
 return err
}

// Templates are copied on application. Changes never rewrite existing entries.
func templateAction(db *sql.DB,r Request)(any,error){
 if r.Op=="templates"{
  rows,err:=db.Query("SELECT id,rev,body FROM templates ORDER BY name COLLATE NOCASE")
  if err!=nil{return nil,err}
  defer rows.Close()
  list:=[]Blueprint{}
  for rows.Next(){
   var b Blueprint
   var raw string
   var id,rev int64
   if err=rows.Scan(&id,&rev,&raw);err!=nil{return nil,err}
   if json.Unmarshal([]byte(raw),&b)!=nil{return nil,invalid}
   b.ID=id;b.Rev=rev
   list=append(list,b)
  }
  return list,rows.Err()
 }
 b:=r.Template
 if b==nil{return nil,invalid}
 tx,err:=db.Begin();if err!=nil{return nil,err};defer tx.Rollback()
 var result sql.Result
 if r.Op=="removeTemplate"{
  result,err=tx.Exec("DELETE FROM templates WHERE id=? AND rev=?",b.ID,b.Rev)
 }else{
  if b.Fields==nil{b.Fields=[]Field{}}
  if b.Roles==nil{b.Roles=[]string{}}
  b.Name=strings.TrimSpace(b.Name)
  paths,e:=tags(b.Tags)
  if e!=nil||len(paths)>100||!validDisplay(b.Presentation)||len(b.Fields)>60{return nil,invalid}
  b.Tags=strings.Join(paths," ")
  seen:=map[string]bool{}
  for n,f:=range b.Fields{
   name:=strings.TrimSpace(f.Name)
   if name==""||name=="来源链接"||seen[name]||len(name)>120{return nil,invalid}
   seen[name]=true;b.Fields[n].Name=name
   switch f.Kind{case "文本","数字","日期","布尔":case "枚举":if !exists(tx,"SELECT 1 FROM prop_defs WHERE name=? AND kind='枚举'",name){return nil,invalid};default:return nil,invalid}
   if f.Value!=""{return nil,invalid}
  }
  // Templates register their suggested schema atomically, even before first use.
  if len(paths)==0&&(len(b.Fields)>0||len(b.Roles)>0){return nil,invalid}
  if e=registerPaths(tx,paths);e!=nil{return nil,e}
  for _,f:=range b.Fields{
   if path:=managedOwner(f.Name);path!=""&&(path!=profileTag||f.Name=="观看记录"){return nil,invalid}
   inherited:=false
   for _,p:=range paths{
    if exists(tx,"SELECT 1 FROM bindings b JOIN prop_defs d ON d.name=b.name WHERE b.name=?1 AND d.kind=?2 AND b.path<>'' AND (?3=b.path OR substr(?3,1,length(b.path)+1)=b.path||'/')",f.Name,f.Kind,p){inherited=true;break}
   }
   if !inherited{if e=grantField(tx,0,paths[0],f);e!=nil{return nil,e}}
  }
  for _,role:=range b.Roles{
   if role=="所属收藏"{return nil,invalid}
   inherited:=false
   for _,p:=range paths{
    if exists(tx,"SELECT 1 FROM tag_roles WHERE role=?1 AND (?2=path OR substr(?2,1,length(path)+1)=path||'/')",role,p){inherited=true;break}
   }
   if inherited{continue}
   if exists(tx,"SELECT 1 FROM role_defs WHERE name=?",role){
    if _,e=tx.Exec("INSERT OR IGNORE INTO tag_roles VALUES(?,?)",paths[0],role);e!=nil{return nil,e}
   }else if e=bindRole(tx,Rule{Path:paths[0],Role:role});e!=nil{return nil,e}
  }
  raw,e:=json.Marshal(b);if e!=nil{return nil,e}
  if b.ID==0{
   result,err=tx.Exec("INSERT INTO templates(name,rev,body) VALUES(?,1,?)",b.Name,string(raw))
   if err!=nil{return nil,err}
   b.ID,err=result.LastInsertId();b.Rev=1
   if err!=nil{return nil,err};return b,tx.Commit()
  }
  result,err=tx.Exec("UPDATE templates SET name=?,body=?,rev=rev+1 WHERE id=? AND rev=?",b.Name,string(raw),b.ID,b.Rev)
  b.Rev++
 }
 if err!=nil{return nil,err}
 if n,e:=result.RowsAffected();e!=nil||n!=1{return nil,invalid}
 return b,tx.Commit()
}

const templateChoiceDDL = "CREATE TABLE IF NOT EXISTS template_choices(name TEXT PRIMARY KEY)"
const setupMarker = "@setup-complete"

type TemplateState struct {
 Enabled []string
 Custom []Blueprint
 Media bool
 First bool
 DataDir,BackupDir string
}

// Independent keys let two tabs change different presets without replacing
// one another's choices. A completed empty setup is distinct from a new store.
func templateState(db *sql.DB,r Request)(TemplateState,error){
 s:=TemplateState{Enabled:[]string{},First:true}
 switch r.Op{
 case "setModule":
  if r.Key!="media"{return s,invalid}
  if _,e:=db.Exec("INSERT OR REPLACE INTO library_modules VALUES(?,?)",r.Key,r.Replace);e!=nil{return s,e}
 case "setPreset":
  switch r.Key{
  case "网页","图片","插画","网络视频","影片","画师","作者","演员","创作者","游戏","小说","书籍","音乐","写作","笔记":
  default:return s,invalid
  }
  q:="DELETE FROM template_choices WHERE name=?"
  if r.Replace{q="INSERT OR IGNORE INTO template_choices VALUES(?)"}
  if _,e:=db.Exec(q,r.Key);e!=nil{return s,e}
 case "finishSetup":
  if _,e:=db.Exec("INSERT OR IGNORE INTO template_choices VALUES(?)",setupMarker);e!=nil{return s,e}
 case "templateState":
 default:return s,invalid
 }
 s.Media=mediaActive(db)
 list,e:=templateAction(db,Request{Op:"templates"});if e!=nil{return s,e}
 s.Custom=list.([]Blueprint)
 rows,e:=db.Query("SELECT name FROM template_choices ORDER BY name");if e!=nil{return s,e}
 defer rows.Close()
 for rows.Next(){
  var key string
  if e=rows.Scan(&key);e!=nil{return s,e}
  if key==setupMarker{s.First=false}else{s.Enabled=append(s.Enabled,key)}
 }
 return s,rows.Err()
}
