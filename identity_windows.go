package main

import (
 "database/sql"
 "net/url"
 "strings"
)

type WebID struct{Site,Kind,Key string}
type WebHit struct{WebID; ID int64; Trashed bool}
const identityDDL=`
CREATE TABLE IF NOT EXISTS web_ids(site TEXT,kind TEXT,code TEXT,item INTEGER,href TEXT,
 PRIMARY KEY(site,kind,code));
CREATE INDEX IF NOT EXISTS web_item ON web_ids(item);
CREATE TRIGGER IF NOT EXISTS remove_web AFTER DELETE ON fields WHEN old.name='来源链接'
 BEGIN DELETE FROM web_ids WHERE item=old.item AND href=old.value; END;
CREATE TRIGGER IF NOT EXISTS remove_item_ids AFTER DELETE ON items
 BEGIN DELETE FROM web_ids WHERE item=old.id; END;`

func webID(raw string)(WebID,error){
 u,e:=url.Parse(raw)
 if e!=nil||u.Hostname()==""||u.User!=nil||(u.Scheme!="https"&&u.Scheme!="http")||len(raw)>8192||strings.ContainsAny(raw," \t\r\n\\"){return WebID{},invalid}
 u.Host=strings.ToLower(u.Host)
 if u.Scheme=="https"&&u.Port()=="443"||u.Scheme=="http"&&u.Port()=="80"{u.Host=strings.TrimSuffix(u.Host,":"+u.Port())}
 if u.Path==""{u.Path="/"}
 fallback:=WebID{"url","page",u.String()}
 return fallback,nil
}

func (id WebID) valid()bool{
 return id.Site!="url"&&extensionID.MatchString(id.Site)&&extensionID.MatchString(id.Kind)&&
  id.Key!=""&&len(id.Key)<=512&&strings.TrimSpace(id.Key)==id.Key&&!strings.ContainsAny(id.Key,"\x00\r\n")
}
func attachIDs(tx *sql.Tx,item int64,ids []WebID)error{
 if len(ids)>32{return invalid}
 for _,id:=range ids{
  if !id.valid()||exists(tx,"SELECT 1 FROM web_ids WHERE site=? AND kind=? AND code=? AND item<>?",id.Site,id.Kind,id.Key,item){return invalid}
  if _,e:=tx.Exec("INSERT OR IGNORE INTO web_ids VALUES(?,?,?,?, '')",id.Site,id.Kind,id.Key,item);e!=nil{return e}
 }
 return nil
}

func addWebID(tx *sql.Tx,item int64,href string,legacy bool)error{
 id,e:=webID(href);if e!=nil{if legacy{return nil};return e}
 if !legacy&&exists(tx,"SELECT 1 FROM web_ids WHERE site=? AND kind=? AND code=? AND item<>?",id.Site,id.Kind,id.Key,item){return invalid}
 _,e=tx.Exec("INSERT OR IGNORE INTO web_ids VALUES(?,?,?,?,?)",id.Site,id.Kind,id.Key,item,href)
 return e
}
func seedWeb(tx *sql.Tx)error{
 rows,e:=tx.Query("SELECT item,value FROM fields WHERE name='来源链接' ORDER BY item");if e!=nil{return e}
 defer rows.Close()
 for rows.Next(){
  var item int64;var href string
  if e=rows.Scan(&item,&href);e!=nil{return e}
  if e=addWebID(tx,item,href,true);e!=nil{return e}
 }
 return rows.Err()
}
func setupWeb(db *sql.DB)error{
 tx,e:=db.Begin();if e!=nil{return e};defer tx.Rollback()
 fresh:=!exists(tx,"SELECT 1 FROM sqlite_master WHERE name='web_ids'")
 if _,e=tx.Exec(identityDDL);e!=nil{return e}
 if fresh{if e=seedWeb(tx);e!=nil{return e}}
 return tx.Commit()
}

func lookupID(db *sql.DB,id WebID)(WebHit,error){
 out:=WebHit{WebID:id}
 e:=db.QueryRow("SELECT item,item IN (SELECT item FROM trash) FROM web_ids WHERE site=? AND kind=? AND code=?",id.Site,id.Kind,id.Key).Scan(&out.ID,&out.Trashed)
 if e==sql.ErrNoRows{e=nil}
 return out,e
}
func findWeb(db *sql.DB,href string)(WebHit,error){
 id,e:=webID(href);if e!=nil{return WebHit{},e}
 return lookupID(db,id)
}
