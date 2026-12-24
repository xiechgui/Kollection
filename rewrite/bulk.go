package main

import("database/sql";"strings")

type Selection struct{ID,Rev int64}
func batch(db *sql.DB,r Request)error{
 if len(r.Selected)==0||len(r.Selected)>30{return invalid}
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
   q:="INSERT INTO fields(item,name,kind,value) VALUES(?,?,'文本',?) ON CONFLICT(item,name) DO NOTHING"
   if r.Replace{q="INSERT INTO fields(item,name,kind,value) VALUES(?,?,'文本',?) ON CONFLICT(item,name) DO UPDATE SET value=excluded.value WHERE fields.kind='文本'"}
   result,er:=tx.Exec(q,s.ID,key,r.Value);if er!=nil{return er}
   if n,_:=result.RowsAffected();n!=1&&r.Replace{return invalid}
  }
 }
 return tx.Commit()
}
