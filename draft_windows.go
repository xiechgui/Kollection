package main

import (
 "database/sql"
 "encoding/json"
 "time"
)
const draftDDL="CREATE TABLE IF NOT EXISTS editor_drafts(id TEXT PRIMARY KEY, title TEXT NOT NULL, body TEXT NOT NULL, stamp INTEGER NOT NULL)"
type draftSummary struct{ID,Title string;Stamp int64}
func draftAction(db *sql.DB,r Request)(any,error){
 if r.Op=="drafts"{
  rows,e:=db.Query("SELECT id,title,stamp FROM editor_drafts ORDER BY stamp DESC,id")
  if e!=nil{return nil,e};defer rows.Close()
  out:=[]draftSummary{}
  for rows.Next(){var d draftSummary;if e=rows.Scan(&d.ID,&d.Title,&d.Stamp);e!=nil{return nil,e};out=append(out,d)}
  return out,rows.Err()
 }
 if !bookID.MatchString(r.Key){return nil,invalid}
 switch r.Op{
 case "draftWrite":
  var d struct{Item *struct{Title string}}
  if len(r.Value)>1536<<10||json.Unmarshal([]byte(r.Value),&d)!=nil||d.Item==nil{return nil,invalid}
  title:=[]rune(d.Item.Title);if len(title)>100{title=title[:100]}
  _,e:=db.Exec("INSERT OR REPLACE INTO editor_drafts(id,title,body,stamp) VALUES(?,?,?,?)",r.Key,string(title),r.Value,time.Now().UnixMilli())
  return true,e
 case "draftDelete":
  _,e:=db.Exec("DELETE FROM editor_drafts WHERE id=?",r.Key);return true,e
 case "draftRead":
  var data string
  e:=db.QueryRow("SELECT body FROM editor_drafts WHERE id=?",r.Key).Scan(&data)
  return data,e
 }
 return nil,invalid
}
