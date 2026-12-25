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
 var result sql.Result
 var err error
 if r.Op=="removeTemplate"{
  result,err=db.Exec("DELETE FROM templates WHERE id=? AND rev=?",b.ID,b.Rev)
 }else{
  b.Name=strings.TrimSpace(b.Name)
  paths,e:=tags(b.Tags)
  if e!=nil||len(paths)>100||!validDisplay(b.Presentation)||len(b.Fields)>60{return nil,invalid}
  b.Tags=strings.Join(paths," ")
  seen:=map[string]bool{}
  for n,f:=range b.Fields{
   name:=strings.TrimSpace(f.Name)
   if name==""||name=="来源链接"||seen[name]||len(name)>120{return nil,invalid}
   seen[name]=true;b.Fields[n].Name=name
   switch f.Kind{case "文本","数字","日期","布尔":default:return nil,invalid}
   if f.Value!=""{return nil,invalid}
  }
  raw,e:=json.Marshal(b);if e!=nil{return nil,e}
  if b.ID==0{
   result,err=db.Exec("INSERT INTO templates(name,rev,body) VALUES(?,1,?)",b.Name,string(raw))
   if err!=nil{return nil,err}
   b.ID,err=result.LastInsertId();b.Rev=1
   return b,err
  }
  result,err=db.Exec("UPDATE templates SET name=?,body=?,rev=rev+1 WHERE id=? AND rev=?",b.Name,string(raw),b.ID,b.Rev)
  b.Rev++
 }
 if err!=nil{return nil,err}
 if n,e:=result.RowsAffected();e!=nil||n!=1{return nil,invalid}
 return b,nil
}
