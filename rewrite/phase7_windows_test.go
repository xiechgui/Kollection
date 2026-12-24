package main
import("testing";"os";"path/filepath";"time")
func TestV7(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 token,e:=l.unlock("dummy-credential-007",true);if e!=nil{t.Fatal(e)}
 defer l.lock(token)
 db:=l.sessions[token].db
 for n:=0;n<35;n++{if e=save(db,Item{Title:"fixture"});e!=nil{t.Fatal(e)}}
 var all Result
 if e=collect(db,true,Request{Op:"matches"},&all);e!=nil||len(all.Selected)!=35{t.Fatal(e,len(all.Selected))}
 if e=batch(db,Request{Selected:all.Selected,AddTags:"测试"});e!=nil{t.Fatal(e)}
 if e=saveProfile(db,Request{Focus:1,Kind:"watch",Item:Item{Profile:Personal{Rating:4,Favorite:true}}});e!=nil{t.Fatal(e)}
 var filtered Result
 if e=collect(db,true,Request{Criteria:Criteria{Rating:4,State:"已看",Favorite:true}},&filtered);e!=nil||filtered.Total!=1||len(filtered.Items[0].Profile.History)!=1{t.Fatal(e,filtered.Total)}
 root:=t.TempDir()
 for _,name:=range []string{"ABC-001.mp4","ABC-002.mp4","ABC-003.mp4"}{
  data:="same";if name=="ABC-003.mp4"{data="diff"}
  if e=os.WriteFile(filepath.Join(root,name),[]byte(data),0600);e!=nil{t.Fatal(e)}
 }
 l.Lock();_,e=l.scan(token,root);l.Unlock();if e!=nil{t.Fatal(e)}
 l.Lock();_,e=l.job(token,Request{Op:"jobStart",Root:root,Kind:"重复检测"});l.Unlock();if e!=nil{t.Fatal(e)}
 for n:=0;n<100;n++{time.Sleep(30*time.Millisecond);l.Lock();finished:=l.worker=="";l.Unlock();if finished{break}}
 l.Lock();defer l.Unlock()
 j,e:=l.job(token,Request{Op:"jobStatus"});if e!=nil||j.State!="已完成"||j.Done!=3{t.Fatal(j,e)}
 hits,e:=duplicates(db);if e!=nil||len(hits)!=2{t.Fatal(e,len(hits))}
 o,e:=overview(db);if e!=nil||o.Bytes!=12||o.Movies!=3||o.Watched!=1{t.Fatal(e,o)}
 if e=relocate(db,root,"Z:"+root[2:]);e!=nil{t.Fatal(e)}
 if e=relocate(db,"Z:"+root[2:],root);e!=nil{t.Fatal(e)}
 cfg,e:=provider("javbus");if e!=nil||cfg.URL!="https://www.javbus.com/{code}"{t.Fatal(e)}
 if _,e=db.Exec("INSERT INTO disabled VALUES('javbus')");e!=nil||enabled(db,"javbus"){t.Fatal(e)}
}
