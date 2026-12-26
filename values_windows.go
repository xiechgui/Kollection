package main

import (
 "database/sql"
 "strings"
)

// Remember which definitions were granted before a tag edit. A stale form must
// never create a new grant for a field or role just removed from this item.
type grants struct{props,roles map[string]bool}
func previous(tx *sql.Tx,id int64)(grants,error){
 g:=grants{map[string]bool{},map[string]bool{}}
 rows,e:=tx.Query("SELECT 0,name FROM active_props WHERE item=?1 UNION SELECT 1,role FROM active_roles WHERE item=?1",id)
 if e!=nil{return g,e};defer rows.Close()
 for rows.Next(){var k int;var name string;if e=rows.Scan(&k,&name);e!=nil{return g,e};if k==0{g.props[name]=true}else{g.roles[name]=true}}
 return g,rows.Err()
}
func grantField(tx *sql.Tx,id int64,owner string,f Field)error{
 if owner==""||managedOwner(strings.TrimSpace(f.Name))!=""{return invalid}
 var mode,choices string
 e:=tx.QueryRow("SELECT mode,choices FROM prop_defs WHERE name=?",f.Name).Scan(&mode,&choices)
 if e!=nil&&e!=sql.ErrNoRows{return e}
 return bind(tx,Rule{Path:owner,Name:f.Name,Kind:f.Kind,Mode:mode,Choices:choices})
}
func firstTag(paths []string)string{if len(paths)==0{return ""};return paths[0]}
func writeValues(tx *sql.Tx,id int64,paths []string,old grants,edge int64,role string,fields []Field)error{
 if len(fields)>500{return invalid}
 used:=map[string]map[string]bool{}
 for _,f:=range fields{
  f.Name=strings.TrimSpace(f.Name)
  if f.Name==""{return invalid}
  if path:=managedOwner(f.Name);path!=""{
   if path!=profileTag||f.Name=="观看记录"||edge!=0{return invalid}
   if f.Name=="个人评分"&&(len(f.Value)!=1||f.Value<"1"||f.Value>"5"){return invalid}
  }
  if edge==0{
   if !exists(tx,"SELECT 1 FROM active_props WHERE item=? AND name=?",id,f.Name){
    if old.props[f.Name]{continue}
    if err:=grantField(tx,id,firstTag(paths),f);err!=nil{return err}
   }
  }else if !exists(tx,"SELECT 1 FROM bindings WHERE role=? AND name=?",role,f.Name){return invalid}
  var kind,mode,choices string
  if e:=tx.QueryRow("SELECT kind,mode,choices FROM prop_defs WHERE name=?",f.Name).Scan(&kind,&mode,&choices);e!=nil{return e}
  if kind!=f.Kind||!validValue(kind,choices,f.Value){return invalid}
  if used[f.Name]==nil{used[f.Name]=map[string]bool{}}
  values:=used[f.Name]
  if mode=="单值"&&len(values)>0||mode=="集合"&&values[f.Value]{return invalid}
  values[f.Value]=true
  var e error
  if edge==0{_,e=tx.Exec("INSERT INTO fields VALUES(?,?,?,?)",id,f.Name,kind,f.Value)
  }else{_,e=tx.Exec("INSERT INTO edge_values VALUES(?,?,?,?)",edge,f.Name,kind,f.Value)}
  if e!=nil{return e}
 }
 return fillRequired(tx,id,edge,role)
}
func fillRequired(tx *sql.Tx,id,edge int64,role string)error{
 q:="SELECT b.name,p.kind,b.initial,b.required FROM active_props b JOIN prop_defs p ON p.name=b.name WHERE b.item=? AND NOT EXISTS(SELECT 1 FROM fields f WHERE f.item=b.item AND f.name=b.name AND trim(f.value)<>'') ORDER BY b.required DESC,b.position,length(b.path) DESC,b.path"
 args:=[]any{id}
 if edge!=0{
  q="SELECT b.name,p.kind,b.initial,b.required FROM bindings b JOIN prop_defs p ON p.name=b.name WHERE b.role=? AND NOT EXISTS(SELECT 1 FROM edge_values v WHERE v.edge=? AND v.name=b.name AND trim(v.value)<>'')"
  args=[]any{role,edge}
 }
 rows,e:=tx.Query(q,args...);if e!=nil{return e}
 var defaults []Field
 needed:=map[string]bool{}
 done:=map[string]bool{}
 for rows.Next(){
  var f Field;var req bool
  if e=rows.Scan(&f.Name,&f.Kind,&f.Value,&req);e!=nil{rows.Close();return e}
  if req{needed[f.Name]=true}
  if f.Value!=""&&!done[f.Name]{defaults=append(defaults,f);done[f.Name]=true}
 }
 rows.Close();if rows.Err()!=nil{return rows.Err()}
 for name:=range needed{if !done[name]{return invalid}}
 for _,f:=range defaults{
  if edge==0{
   if _,e=tx.Exec("DELETE FROM fields WHERE item=? AND name=?",id,f.Name);e!=nil{return e}
   _,e=tx.Exec("INSERT INTO fields VALUES(?,?,?,?)",id,f.Name,f.Kind,f.Value)
  }else{
   if _,e=tx.Exec("DELETE FROM edge_values WHERE edge=? AND name=?",edge,f.Name);e!=nil{return e}
   _,e=tx.Exec("INSERT INTO edge_values VALUES(?,?,?,?)",edge,f.Name,f.Kind,f.Value)
  }
  if e!=nil{return e}
 }
 return nil
}

func writeLinks(tx *sql.Tx,i Item,paths []string,old grants)error{
 ids:=map[int64]bool{}
 rows,e:=tx.Query("SELECT id FROM links WHERE item=?",i.ID);if e!=nil{return e}
 for rows.Next(){var id int64;if e=rows.Scan(&id);e!=nil{rows.Close();return e};ids[id]=true}
 rows.Close();if rows.Err()!=nil{return rows.Err()}
 type pair struct{role string;target int64}
 seen:=map[pair]bool{}
 for _,l:=range i.Links{
  if l.Role=="所属收藏"||exists(tx,"SELECT 1 FROM links WHERE id=? AND role='所属收藏'",l.ID){
   if l.Role!="所属收藏"||!exists(tx,"SELECT 1 FROM links WHERE id=? AND item=? AND target=? AND role='所属收藏'",l.ID,i.ID,l.Target){return invalid}
   delete(ids,l.ID);continue
  }
  l.Role=strings.TrimSpace(l.Role)
  if !exists(tx,"SELECT 1 FROM active_roles WHERE item=? AND role=?",i.ID,l.Role){
   if old.roles[l.Role]{continue}
   path:=firstTag(paths)
   if path==""{return invalid}
   if exists(tx,"SELECT 1 FROM role_defs WHERE name=?",l.Role){
    if _,e=tx.Exec("INSERT OR IGNORE INTO tag_roles VALUES(?,?)",path,l.Role);e!=nil{return e}
   }else if e=bindRole(tx,Rule{Path:path,Role:l.Role});e!=nil{return e}
  }
  var target string;var multiple bool
  if e=tx.QueryRow("SELECT target_tag,multiple FROM role_defs WHERE name=?",l.Role).Scan(&target,&multiple);e!=nil{return e}
  k:=pair{l.Role,l.Target}
  if l.Target==i.ID||seen[k]&&!multiple||!exists(tx,"SELECT 1 FROM items WHERE id=? AND id NOT IN(SELECT item FROM trash)",l.Target){return invalid}
  if target!=""&&!exists(tx,"SELECT 1 FROM membership WHERE item=? AND path=?",l.Target,target){return invalid}
  seen[k]=true
  if l.ID==0{
   res,err:=tx.Exec("INSERT INTO links(item,role,target) VALUES(?,?,?)",i.ID,l.Role,l.Target);if err!=nil{return err}
   l.ID,e=res.LastInsertId();if e!=nil{return e}
  }else{
   if !ids[l.ID]{return invalid}
   delete(ids,l.ID)
   if _,e=tx.Exec("UPDATE links SET role=?,target=? WHERE id=?",l.Role,l.Target,l.ID);e!=nil{return e}
   if _,e=tx.Exec("DELETE FROM edge_values WHERE edge=?",l.ID);e!=nil{return e}
  }
  if e=writeValues(tx,i.ID,nil,old,l.ID,l.Role,l.Fields);e!=nil{return e}
 }
 for id:=range ids{if _,e=tx.Exec("DELETE FROM links WHERE id=? AND role<>'所属收藏'",id);e!=nil{return e}}
 return checkTarget(tx,i.ID)
}
func checkTarget(tx *sql.Tx,id int64)error{
 if exists(tx,"SELECT 1 FROM file_nodes WHERE file=?1 AND kind='视频' AND NOT EXISTS(SELECT 1 FROM membership WHERE item=?1 AND path='文件/视频')",id){return invalid}
 if exists(tx,"SELECT 1 FROM file_nodes WHERE file=?1 AND NOT EXISTS(SELECT 1 FROM membership WHERE item=?1 AND path='文件')",id){return invalid}
 if exists(tx,"SELECT 1 FROM links l JOIN role_defs r ON r.name=l.role WHERE l.target=? AND r.target_tag<>'' AND NOT EXISTS(SELECT 1 FROM membership m WHERE m.item=l.target AND m.path=r.target_tag)",id){return invalid}
 return nil
}
func prune(tx *sql.Tx,id int64)error{
 for _,q:=range []string{
  "DELETE FROM fields WHERE item=?1 AND name NOT IN (SELECT name FROM active_props WHERE item=?1)",
  "DELETE FROM links WHERE item=?1 AND role NOT IN (SELECT role FROM active_roles WHERE item=?1)",
 }{if _,e:=tx.Exec(q,id);e!=nil{return e}}
 if e:=checkTarget(tx,id);e!=nil{return e}
 return fillRequired(tx,id,0,"")
}
