package main
import("testing";"strings";"path/filepath";"os";"bytes")
func TestPrivateRoundTrip(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 key:="test-only-credential"
 token,e:=l.unlock(key,true);if e!=nil{t.Fatal(e)}
 db:=l.sessions[token].db
 for _,title:=range []string{"One","Two"}{
  if e=save(db,Item{Title:title,Tags:"影片",RelatedItems:[]RelatedInput{{Role:"演员",Tag:"人物/演员",Title:title+"actor"}}});e!=nil{t.Fatal(e)}
 }
 if e=setAliases(db,Request{Focus:4,Item:Item{Rev:1},Aliases:[]string{"二"}});e!=nil{t.Fatal(e)}
 if e=merge(db,Request{Focus:2,Other:4,Item:Item{Rev:1},OtherRev:2});e!=nil{t.Fatal(e)}
 var n int
 if e=db.QueryRow("SELECT count(*) FROM links WHERE target=2").Scan(&n);e!=nil||n!=2{t.Fatal(e,n)}
 if e=batch(db,Request{Selected:[]Selection{{1,1},{3,99}},Note:"rollback"});e==nil{t.Fatal("conflict")}
 if e=batch(db,Request{Selected:[]Selection{{1,1},{3,2}},Note:marker,AddTags:"测试/资料"});e!=nil{t.Fatal(e)}
 path:=filepath.Join(t.TempDir(),"Test 1.mp4")
 if e=os.WriteFile(path,[]byte("123"),0600);e!=nil{t.Fatal(e)}
 st,_:=os.Stat(path)
 _,e=db.Exec("INSERT INTO roots(path) VALUES('test');INSERT INTO videos VALUES(?,'test',1,3,?,0)",path,st.ModTime().UnixNano());if e!=nil{t.Fatal(e)}
 if _,e=targetFile(db,1);e!=nil{t.Fatal(e)}
 if _,e=targetFile(db,99);e==nil{t.Fatal("unknown video")}
 if e=os.WriteFile(path,[]byte("12345"),0600);e!=nil{t.Fatal(e)}
 if _,e=targetFile(db,1);e==nil{t.Fatal("changed video")}
 if _,e=db.Exec("INSERT INTO artwork VALUES(1,?)",[]byte(marker));e!=nil{t.Fatal(e)}
 l.book=&Book{bookLabel:bookLabel{ID:"store"},file:filepath.Join(l.folder,"store.db"),Encrypted:true};l.book.paths()
 delete(l.sessions,"plain")
 list,e:=l.backups(token,Request{Op:"backup",Password:key});if e!=nil||len(list)!=1{t.Fatal(e)}
 raw,e:=os.ReadFile(filepath.Join(l.folder,"backups",list[0]));if e!=nil||bytes.Contains(raw,[]byte(marker)){t.Fatal("backup leak")}
 if _,e=db.Exec("UPDATE items SET note='changed'");e!=nil{t.Fatal(e)}
 if _,e=l.backups(token,Request{Op:"restore",Password:key,Snapshot:list[0]});e!=nil{t.Fatal(e)}
 if len(l.sessions)!=0{t.Fatal("session")}
 token,e=l.unlock(key,false);if e!=nil{t.Fatal(e)};defer l.lock(token)
 db=l.sessions[token].db
 if e=db.QueryRow("SELECT count(*) FROM items WHERE note=?",marker).Scan(&n);e!=nil||n!=2{t.Fatal(n,e)}
 if e=db.QueryRow("SELECT count(*) FROM aliases WHERE item=2").Scan(&n);e!=nil||n!=2{t.Fatal(n,e)}
}

func TestFanzaConfiguration(t *testing.T){
 t.Setenv("KOLLECTION_DMM_API_ID","")
 t.Setenv("KOLLECTION_DMM_AFFILIATE_ID","test-990")
 if _,e:=provider("fanza");e==nil{t.Fatal("missing credential accepted")}
 t.Setenv("KOLLECTION_DMM_API_ID","demo&encoded")
 p,e:=provider("fanza")
 if e!=nil||!strings.HasPrefix(p.URL,"https://api.dmm.com/affiliate/v3/ItemList?")||!strings.Contains(p.URL,"api_id=demo%26encoded")||!strings.Contains(p.URL,"site=FANZA")||!strings.Contains(p.URL,"keyword={code}"){t.Fatal("provider URL")}
}
