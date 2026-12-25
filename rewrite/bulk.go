package main

import("database/sql";"strings")

type Selection struct{ID,Rev int64}
func batch(db *sql.DB,r Request)error{
 if len(r.Selected)==0{return invalid}
 plus,e:=tags(r.AddTags);if e!=nil{return e}
 minus,e:=tags(r.RemoveTags);if e!=nil{return e}
 key:=strings.TrimSpace(r.Key)
 if len(plus)+len(minus)==0&&key==""&&r.Note==""{return invalid}
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 for _,s:=range r.Selected{
  var raw,note string
  if e=tx.QueryRow("SELECT tags,note FROM items WHERE id=? AND rev=?",s.ID,s.Rev).Scan(&raw,&note);e!=nil{return e}
  keep:=[]string{}
  for _,p:=range strings.Fields(raw){
   drop:=false
   for _,m:=range minus{if m==p{drop=true}}
   if !drop{keep=append(keep,p)}
  }
  paths,err:=tags(strings.Join(append(keep,plus...)," "));if err!=nil||len(paths)>100{return invalid}
  if r.Note!=""{note=strings.TrimSpace(note+"\n"+r.Note)}
  if _,e=tx.Exec("UPDATE items SET tags=?,note=?,rev=rev+1 WHERE id=?",strings.Join(paths," "),note,s.ID);e!=nil{return e}
  if _,e=tx.Exec("DELETE FROM membership WHERE item=?",s.ID);e!=nil{return e}
  if e=indexTags(tx,s.ID,paths);e!=nil{return e}
  if key!=""{
   if !exists(tx,"SELECT 1 FROM fields WHERE item=? AND name=?",s.ID,key)||r.Replace{
    if _,e=tx.Exec("DELETE FROM fields WHERE item=? AND name=?",s.ID,key);e!=nil{return e}
    if e=writeValues(tx,s.ID,paths,grants{},0,"",[]Field{{key,"文本",r.Value}});e!=nil{return e}
   }
  }
  if e=prune(tx,s.ID);e!=nil{return e}
 }
 return tx.Commit()
}
