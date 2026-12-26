package main

import (
 "database/sql"
 "encoding/json"
 "strings"
)

// Planning and committing use the same code, including validation and defaults.
type Change struct{
 Kind,From,To,Type,Choices string
 Apply bool
}
type Report struct{Tags,Items,Values,Templates,Filters int}
func under(path,root string)bool{return path==root||strings.HasPrefix(path,root+"/")}
func (c Change) path(s string)string{
 if c.Kind!="property"&&under(s,c.From){return c.To+s[len(c.From):]}
 return s
}
func (c Change) prop(s string)string{
 if c.Kind=="property"&&c.From==s{return c.To}
 return s
}
func (c Change) labels(raw string)(string,error){
 a:=strings.Fields(raw)
 for n,p:=range a{a[n]=c.path(p)}
 paths,e:=tags(strings.Join(a," "));return strings.Join(paths," "),e
}
func (c Change) filter(v any){
 switch x:=v.(type){
 case map[string]any:
  for key,a:=range x{
   if s,ok:=a.(string);ok{
    switch key{
    case "Tag","Exclude":x[key]=c.path(s)
    case "FieldName","EdgeName","Property":x[key]=c.prop(s)
    }
   }else{c.filter(a)}
  }
 case []any:for _,a:=range x{c.filter(a)}
 }
}
func (c Change) dependencies(tx *sql.Tx,r *Report)error{
 for _,table:=range []string{"templates","smart"}{
  col:="body";if table=="smart"{col="rule"}
  rows,e:=tx.Query("SELECT rowid,"+col+" FROM "+table);if e!=nil{return e}
  updates:=map[int64]string{}
  for rows.Next(){
   var id int64;var raw string
   if e=rows.Scan(&id,&raw);e!=nil{rows.Close();return e}
   var out []byte
   if table=="templates"{
    var b Blueprint
    if json.Unmarshal([]byte(raw),&b)!=nil{rows.Close();return invalid}
    old:=b.Tags
    b.Tags,e=c.labels(old);if e!=nil{rows.Close();return e}
    changed:=old!=b.Tags
    for n,f:=range b.Fields{
     if c.Kind=="property"&&f.Name==c.From{b.Fields[n].Name=c.To;b.Fields[n].Kind=c.Type;changed=true}
    }
    if !changed{continue}
    out,e=json.Marshal(b);r.Templates++
   }else{
    var v map[string]any
    if json.Unmarshal([]byte(raw),&v)!=nil{rows.Close();return invalid}
    prev,_:=json.Marshal(v);c.filter(v);out,e=json.Marshal(v)
    if string(prev)==string(out){continue};r.Filters++
   }
   if e!=nil{rows.Close();return e};updates[id]=string(out)
  }
  rows.Close();if rows.Err()!=nil{return rows.Err()}
  rev:="";if table=="templates"{rev=",rev=rev+1"}
  for id,b:=range updates{if _,e=tx.Exec("UPDATE "+table+" SET "+col+"=?"+rev+" WHERE rowid=?",b,id);e!=nil{return e}}
 }
 return nil
}

func fixedTag(p string)bool{
 switch p{case "文件","文件/视频","个人记录","人物","人物/演员","影片","影片/待识别","作品/电影","电影":return true}
 return false
}
func (c Change) move(tx *sql.Tx,r *Report)error{
 if !validPath(c.From)||!validPath(c.To)||under(c.To,c.From)||under(c.From,c.To){return invalid}
 present:=exists(tx,"SELECT 1 FROM tag_defs WHERE path=?",c.To)
 if c.Kind!="move"&&c.Kind!="merge"||present!=(c.Kind=="merge"){return invalid}
 rows,e:=tx.Query("SELECT path FROM tag_defs WHERE path=?1 OR substr(path,1,length(?1)+1)=?1||'/' ORDER BY length(path) DESC",c.From)
 if e!=nil{return e}
 var paths []string
 for rows.Next(){
  var p string;if e=rows.Scan(&p);e!=nil{rows.Close();return e}
  if fixedTag(p)||!validPath(c.path(p)){rows.Close();return invalid}
  paths=append(paths,p)
 }
 rows.Close();if rows.Err()!=nil{return rows.Err()}
 if len(paths)==0{return invalid};r.Tags=len(paths)
 for _,p:=range paths{
  to:=c.path(p)
  if e=registerPaths(tx,[]string{to});e!=nil{return e}
  if exists(tx,`SELECT 1 FROM bindings a JOIN bindings b ON a.name=b.name WHERE a.path=? AND b.path=? AND
   (a.required<>b.required OR a.initial<>b.initial OR a.section<>b.section OR a.caption<>b.caption OR a.position<>b.position)`,p,to){return invalid}
  for _,q:=range []string{
   "INSERT OR IGNORE INTO bindings SELECT ?2,role,name,required,initial,position,section,caption FROM bindings WHERE path=?1",
   "INSERT OR IGNORE INTO tag_roles SELECT ?2,role FROM tag_roles WHERE path=?1",
   "UPDATE role_defs SET target_tag=?2 WHERE target_tag=?1",
  }{if _,e=tx.Exec(q,p,to);e!=nil{return e}}
  for _,table:=range []string{"bindings","tag_roles","tag_defs"}{
   if _,e=tx.Exec("DELETE FROM "+table+" WHERE path=?",p);e!=nil{return e}
  }
 }
 // Reindex the entire subtree before checking inbound relations.
 rows,e=tx.Query("SELECT id,tags FROM items WHERE id IN(SELECT item FROM membership WHERE path IN (?,?))",c.From,c.To)
 if e!=nil{return e}
 changed:=map[int64]string{}
 for rows.Next(){
  var id int64;var raw string
  if e=rows.Scan(&id,&raw);e!=nil{rows.Close();return e}
  s,err:=c.labels(raw);if err!=nil{rows.Close();return err};changed[id]=s
 }
 rows.Close();if rows.Err()!=nil{return rows.Err()}
 r.Items=len(changed)
 for id,s:=range changed{
  if _,e=tx.Exec("DELETE FROM membership WHERE item=?",id);e!=nil{return e}
  if e=indexTags(tx,id,strings.Fields(s));e!=nil{return e}
  if _,e=tx.Exec("UPDATE items SET rev=rev+1,tags=? WHERE id=?",s,id);e!=nil{return e}
 }
 for id:=range changed{
  if exists(tx,`SELECT 1 FROM fields WHERE item=?1 AND name NOT IN(SELECT name FROM active_props WHERE item=?1)
   UNION ALL SELECT 1 FROM links WHERE item=?1 AND role NOT IN(SELECT role FROM active_roles WHERE item=?1)`,id){return invalid}
  if e=checkTarget(tx,id);e!=nil{return e}
  if e=fillRequired(tx,id,0,"");e!=nil{return e}
 }
 return nil
}
func refactor(db *sql.DB,c Change)(Report,error){
 var r Report
 tx,e:=db.Begin();if e!=nil{return r,e};defer tx.Rollback()
 if e=c.move(tx,&r);e!=nil{return r,e}
 if e=c.dependencies(tx,&r);e!=nil{return r,e}
 if c.Apply{e=tx.Commit()}
 return r,e
}
