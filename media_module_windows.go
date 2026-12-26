package main

import (
 "database/sql"
 "encoding/json"
 "net/http"
 "strings"
)

const moduleChoiceDDL="CREATE TABLE IF NOT EXISTS library_modules(name TEXT PRIMARY KEY,enabled INTEGER NOT NULL CHECK(enabled IN (0,1)))"

// Previously scanned libraries retain their workflow until explicitly disabled.
func mediaActive(db *sql.DB)bool{
 var active bool
 err:=db.QueryRow("SELECT coalesce((SELECT enabled FROM library_modules WHERE name='media'),EXISTS(SELECT 1 FROM roots) OR EXISTS(SELECT 1 FROM videos))").Scan(&active)
 return err==nil&&active
}
func mediaOperation(op string)bool{
 switch op{
 case "frame","avatar","duplicates","variant","drives","plugins","toggle","play","locate","metadata","analyze","scan","cacheCover","aliases":return true
 }
 return strings.HasPrefix(op,"job")
}
func(l *Library) mediaAPI(w http.ResponseWriter,req Request,t string,s Session){
 fail:=func(){w.WriteHeader(http.StatusForbidden)}
 if !mediaActive(s.db){fail();return}
 if l.worker!=""&&(req.Op=="scan"||req.Op=="analyze"){w.WriteHeader(409);return}
 if req.Op=="frame"{pic,e:=l.frame(t,req);if e!=nil{w.WriteHeader(404);return};w.Header().Set("Content-Type","image/jpeg");w.Write(pic);return}
 if req.Op=="avatar"{
  if len(req.Image)>4<<20{fail();return}
  var n int;if s.db.QueryRow("SELECT count(*) FROM membership WHERE item=? AND path='人物/演员'",req.Focus).Scan(&n)!=nil||n==0{fail();return}
  pic,e:=thumbnail(req.Image);if e!=nil{fail();return}
  if _,e=s.db.Exec("INSERT OR REPLACE INTO artwork VALUES(?,?)",req.Focus,pic);e!=nil{fail();return};w.WriteHeader(204);return
 }
 if req.Op=="duplicates"{out,e:=duplicates(s.db);if e!=nil{fail();return};json.NewEncoder(w).Encode(out);return}
 if req.Op=="variant"{if len(req.Value)>200{fail();return};_,e:=s.db.Exec("INSERT OR REPLACE INTO variants SELECT rowid,? FROM videos WHERE rowid=?",strings.TrimSpace(req.Value),req.VideoID);if e!=nil{fail();return};w.WriteHeader(204);return}
 if req.Op=="drives"{if l.cancel!=nil||l.worker!=""{fail();return};reconnect(s.db);w.WriteHeader(204);return}
 if strings.HasPrefix(req.Op,"job"){
  j,e:=l.job(t,req);if e!=nil{w.WriteHeader(409);return};json.NewEncoder(w).Encode(j);return
 }
 if req.Op=="plugins"||req.Op=="toggle"{
  
  if req.Op=="toggle"{
   if !providerID.MatchString(strings.TrimPrefix(req.Provider,"py:")){fail();return}
   q:="DELETE FROM disabled WHERE name=?";if req.Replace{q="INSERT OR IGNORE INTO disabled VALUES(?)"}
   if _,e:=s.db.Exec(q,req.Provider);e!=nil{fail();return}
  }
  json.NewEncoder(w).Encode(plugins(s.db));return
 }
 if req.Provider!=""&&(req.Op=="metadata"||req.Op=="cacheCover")&&(!enabled(s.db,req.Provider)){fail();return}
 if req.Op=="play"||req.Op=="locate"{if launch(s.db,req.VideoID,req.Op)!=nil{fail();return};w.WriteHeader(204);return}
 if req.Op=="metadata"{if req.Provider=="fanza"{if _,err:=provider("fanza");err!=nil{w.WriteHeader(424);return}};reply,e:=l.metadata(t,req);if e!=nil{w.WriteHeader(422);return};json.NewEncoder(w).Encode(reply);return}
 if req.Op=="analyze"{reply,e:=l.analyze(t,req);if e!=nil{fail();return};json.NewEncoder(w).Encode(reply);return}
 if req.Op=="scan"{summary,e:=l.scan(t,req.Root);if e!=nil{w.WriteHeader(409);return};json.NewEncoder(w).Encode(summary);return}
 if req.Op=="cacheCover"{
  data,e:=l.cover(t,req);if e!=nil{w.WriteHeader(404);return}
  w.Header().Set("Content-Type","image/jpeg");w.Write(data);return
 }
 if req.Op=="aliases"{
  if l.cancel!=nil||setAliases(s.db,req)!=nil{w.WriteHeader(409);return}
  w.WriteHeader(204);return
 }
 fail()
}

func mediaFacets(db *sql.DB,out *Result)error{
  actors,e:=db.Query("SELECT t.id,t.title,count(DISTINCT l.item) FROM links l JOIN items t ON t.id=l.target WHERE l.role='演员' AND l.item NOT IN(SELECT item FROM trash) AND t.id NOT IN(SELECT item FROM trash) GROUP BY t.id ORDER BY 3 DESC,t.title");if e!=nil{return e}
  for actors.Next(){var a Actor;if e=actors.Scan(&a.ID,&a.Name,&a.Count);e!=nil{actors.Close();return e};out.Actors=append(out.Actors,a)}
  actors.Close();if e=actors.Err();e!=nil{return e}
  roots,err:=db.Query("SELECT path FROM roots ORDER BY path");if err!=nil{return err}
  for roots.Next(){var p string;if err=roots.Scan(&p);err!=nil{roots.Close();return err};out.Roots=append(out.Roots,p)}
  roots.Close();if err=roots.Err();err!=nil{return err}
 return nil
}
