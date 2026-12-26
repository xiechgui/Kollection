package main

import(
 "database/sql"
 "encoding/json"
)

type TagView struct{Card,Detail,Columns []string}

func views(db interface{Query(string,...any)(*sql.Rows,error)})(map[string]TagView,error){
 rows,e:=db.Query("SELECT path,body FROM tag_views");if e!=nil{return nil,e};defer rows.Close()
 out:=map[string]TagView{}
 for rows.Next(){
  var path,body string;var v TagView
  if e=rows.Scan(&path,&body);e!=nil{return nil,e}
  if json.Unmarshal([]byte(body),&v)!=nil{return nil,invalid}
  out[path]=v
 }
 return out,rows.Err()
}
func saveView(db *sql.DB,path string,v *TagView)error{
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 if !validPath(path)||!exists(tx,"SELECT 1 FROM tag_defs WHERE path=?",path){return invalid}
 if v==nil{
  if _,e=tx.Exec("DELETE FROM tag_views WHERE path=?",path);e!=nil{return e}
 }else{
  for _,names:=range [][]string{v.Card,v.Detail,v.Columns}{
   seen:=map[string]bool{}
   if len(names)>20{return invalid}
   for _,name:=range names{
    if name=="观看记录"||seen[name]||!exists(tx,"SELECT 1 FROM bindings WHERE role='' AND name=?1 AND (?2=path OR substr(?2,1,length(path)+1)=path||'/')",name,path){return invalid}
    seen[name]=true
   }
  }
  raw,err:=json.Marshal(v);if err!=nil{return err}
  if _,e=tx.Exec("INSERT OR REPLACE INTO tag_views VALUES(?,?)",path,string(raw));e!=nil{return e}
 }
 return tx.Commit()
}
func (c Change) updateViews(tx *sql.Tx)error{
 all,e:=views(tx);if e!=nil{return e}
 for path,v:=range all{
  to:=c.path(path)
  if to!=path{
   if _,ok:=all[to];ok{return invalid}
   if _,e=tx.Exec("DELETE FROM tag_views WHERE path=?",path);e!=nil{return e}
  }
  for _,list:=range [][]string{v.Card,v.Detail,v.Columns}{
   for n,name:=range list{list[n]=c.prop(name)}
  }
  raw,err:=json.Marshal(v);if err!=nil{return err}
  if _,e=tx.Exec("INSERT OR REPLACE INTO tag_views VALUES(?,?)",to,string(raw));e!=nil{return e}
 }
 return nil
}
