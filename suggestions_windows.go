package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "net/http"
 "slices"
 "strings"
 "time"
)

type Preview struct {
 Title string
 Tags []string
 Fields []Field
 Links []Link
 Skipped int
}
func fieldSuggestions(tx *sql.Tx,role string,src []SuggestedField,old []Field)([]Field,int,error){
 out:=[]Field{}
 skipped:=0
 for _,v:=range src{
  if v.Name==""||strings.TrimSpace(v.Name)!=v.Name||len(v.Name)>160||len(v.Value)>8192||
   strings.TrimSpace(v.Value)==""||managedOwner(v.Name)!=""||v.Name=="来源链接"{return nil,0,invalid}
  var kind,mode,choices string
  e:=tx.QueryRow("SELECT kind,mode,choices FROM prop_defs WHERE name=?",v.Name).Scan(&kind,&mode,&choices)
  if e==sql.ErrNoRows{kind=v.Kind;mode="单值"}else if e!=nil{return nil,0,e}
  if v.Kind!=kind||!validValue(kind,choices,v.Value){return nil,0,invalid}
  if role!=""&&!exists(tx,"SELECT 1 FROM bindings WHERE role=? AND name=?",role,v.Name){return nil,0,invalid}
  conflict:=false
  for _,a:=range old{
   if a.Name==v.Name&&(mode=="单值"||a.Value==v.Value){conflict=true;break}
  }
  if conflict{skipped++;continue}
  f:=Field{v.Name,v.Kind,v.Value}
  out=append(out,f);old=append(old,f)
 }
 return out,skipped,nil
}

func previewExtension(db *sql.DB,action string,i Item,p *Proposal)(Preview,error){
 var result Preview
 if p==nil||len(p.Title)>1024||len(p.Tags)>24||len(p.Fields)>64||len(p.Links)>12||action=="import.inspect"&&len(p.Links)>0{return result,invalid}
 tx,e:=db.Begin();if e!=nil{return result,e};defer tx.Rollback()
 if i.ID!=0&&!exists(tx,"SELECT 1 FROM items WHERE id=? AND rev=? AND id NOT IN (SELECT item FROM trash)",i.ID,i.Rev){return result,invalid}
 if i.Title==""{result.Title=strings.TrimSpace(p.Title)}else if p.Title!=""{result.Skipped++}
 paths,e:=tags(i.Tags);if e!=nil{return result,e}
 for _,tag:=range p.Tags{
  if !validPath(tag){return result,invalid}
  if slices.Contains(paths,tag){result.Skipped++;continue}
  paths=append(paths,tag);result.Tags=append(result.Tags,tag)
 }
 if len(paths)>100||len(paths)==0&&(len(p.Fields)>0||len(p.Links)>0){return result,invalid}
 fields,n,e:=fieldSuggestions(tx,"",p.Fields,i.Fields)
 if e!=nil||len(fields)+len(i.Fields)>500{return result,invalid}
 result.Skipped+=n;result.Fields=fields
 for _,v:=range p.Links{
  if len(v.Fields)>24||v.Role=="所属收藏"||v.Role==""||v.Target==""||len(v.Target)>1024{return result,invalid}
  var multiple bool;var targetTag string
  if e=tx.QueryRow("SELECT multiple,target_tag FROM role_defs WHERE name=?",v.Role).Scan(&multiple,&targetTag);e!=nil{return result,invalid}
  allowed:=false
  for _,path:=range paths{
   if exists(tx,"SELECT 1 FROM tag_roles WHERE role=?1 AND (path=?2 OR substr(?2,1,length(path)+1)=path||'/')",v.Role,path){allowed=true;break}
  }
  if !allowed{return result,invalid}
  var count int;var id int64
  e=tx.QueryRow(`SELECT count(*),coalesce(min(id),0) FROM items i WHERE title=?1 AND id<>?2 AND id NOT IN (SELECT item FROM trash)
   AND (?3='' OR EXISTS(SELECT 1 FROM membership WHERE item=i.id AND path=?3))`,v.Target,i.ID,targetTag).Scan(&count,&id)
  if e!=nil{return result,e}
  if count!=1{result.Skipped++;continue}
  values,dup,err:=fieldSuggestions(tx,v.Role,v.Fields,nil)
  if err!=nil||dup>0{return result,invalid}
  seen:=false
  for _,a:=range append(i.Links,result.Links...){
   if a.Role==v.Role&&a.Target==id&&(!multiple||slices.Equal(a.Fields,values)){seen=true;break}
  }
  if seen{result.Skipped++;continue}
  result.Links=append(result.Links,Link{Role:v.Role,Target:id,Title:v.Target,Fields:values})
 }
 if len(result.Links)+len(i.Links)>100{return result,invalid}
 return result,nil
}

// Called with the library mutex held. No SQL connection is held while running
// external code. A lock, revoke, changed file or stale entry invalidates output.
func(l *Library) extensionAPI(w http.ResponseWriter,ctx context.Context,token string,db *sql.DB,r Request){
 reply:=func(v any){json.NewEncoder(w).Encode(v)}
 fail:=func(code string){w.WriteHeader(409);reply(map[string]string{"code":code})}
 if r.Op=="extensionList"{reply(extensions(db));return}
 if !extensionID.MatchString(r.Provider){fail("bad_id");return}
 if r.Op=="extensionEnable"&&!r.Replace{
  if _,e:=db.Exec("DELETE FROM extension_grants WHERE id=?",r.Provider);e!=nil{fail("storage");return}
  l.stopHarvest(db,0,r.Provider)
  db.Exec("DELETE FROM listeners WHERE plugin=?",r.Provider)
  // Each unlocked session has a different handle to the same private store.
  for j:=range l.extensionJobs{if j.id==r.Provider&&(l.book!=nil||(j.db==l.public)==(db==l.public)){j.cancel()}}
  reply(extensions(db));return
 }
 x:=loadExtension(r.Provider)
 if x.Problem!=""||x.Digest!=r.Key{fail("changed");return}
 if r.Op=="extensionEnable"{
  if _,e:=db.Exec("INSERT OR REPLACE INTO extension_grants VALUES(?,?)",x.ID,x.Digest);e!=nil{fail("storage");return}
  reply(extensions(db));return
 }
 if x.API!=1||!granted(db,x)||r.Item.Private==r.Public{fail("not_enabled");return}
 in,e:=project(x.Manifest,r.Kind,r.Item,r.Value);if e!=nil{fail("bad_input");return}
 if len(l.extensionJobs)>=2{fail("busy");return}
 ms:=x.TimeoutMS;if ms==0{ms=5000}
 run,cancel:=context.WithTimeout(ctx,time.Duration(ms)*time.Millisecond)
 defer cancel()
 j:=&extensionJob{token,x.ID,db,cancel}
 if l.extensionJobs==nil{l.extensionJobs=map[*extensionJob]bool{}}
 l.extensionJobs[j]=true
 l.Unlock()
 p,code:=runExtension(run,x,in)
 l.Lock()
 delete(l.extensionJobs,j)
 if token!=""{
  s,ok:=l.sessions[token]
  if !ok||!time.Now().Before(s.until)||!r.Public&&s.db!=db{w.WriteHeader(403);return}
 }
 if run.Err()!=nil{fail("timeout_or_cancel");return}
 if !granted(db,x)||loadExtension(x.ID).Digest!=x.Digest{fail("changed");return}
 if code!=""{fail(code);return}
 out,e:=previewExtension(db,r.Kind,r.Item,p)
 if e!=nil{fail("invalid_suggestion");return}
 reply(out)
}
