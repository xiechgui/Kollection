package main
import("testing";"os";"path/filepath";"time";"context")
func TestMedia(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 defer l.public.Close()
 token,e:=l.unlock("demo-credential-only",true);if e!=nil{t.Fatal(e)}
 defer l.lock(token)
 db:=l.sessions[token].db
 base:=t.TempDir()
 root:=filepath.Join(base,"library")
 dir:=filepath.Join(root,"★3DSVR-1993 Sample 8K")
 if e=os.MkdirAll(dir,0700);e!=nil{t.Fatal(e)}
 write:=func(path string){if err:=os.WriteFile(path,[]byte("fixture"),0600);err!=nil{t.Fatal(err)}}
 for _,name:=range []string{"a.mp4","b.MKV","poster.jpg"}{write(filepath.Join(dir,name))}
 write(filepath.Join(root,"unknown.webm"))
 write(filepath.Join(root,"ABC-002.mp4"))
 scan:=func()Summary{l.Lock();defer l.Unlock();s,err:=l.scan(token,root);if err!=nil{t.Fatal(err)};return s}
 if s:=scan();s.Added!=4||s.Created!=3{t.Fatal(s)}
 var nodes Result
 if e=collect(db,true,Request{Tag:"文件/视频"},&nodes);e!=nil||nodes.Total!=4||len(nodes.Items[0].Videos)!=1{t.Fatal("scanned file items",nodes.Total,e)}
 var r Result
 if e=collect(db,true,Request{Tag:"收藏",Query:"b.MKV",Criteria:Criteria{Favorite:true}},&r);e!=nil||r.Total!=1||len(r.Items[0].Videos)!=2||len(r.Items[0].Fields)!=3||!r.Items[0].Profile.Favorite{t.Fatal(r,e)}
 i:=r.Items[0];i.Title="手动名称";if e=save(db,i);e!=nil{t.Fatal(e)}
 if s:=scan();s.Unchanged!=4||s.Created!=0{t.Fatal(s)}
 if e=os.Remove(filepath.Join(dir,"a.mp4"));e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"b.MKV"),[]byte("changed-size"),0600);e!=nil{t.Fatal(e)}
 if s:=scan();s.Changed!=1||s.Missing!=1{t.Fatal(s)}
 var title string
 if db.QueryRow("SELECT title FROM items WHERE id=?",i.ID).Scan(&title)!=nil||title!=i.Title{t.Fatal("overwritten")}
 if e=os.Rename(root,root+"-offline");e!=nil{t.Fatal(e)}
 if !scan().Offline{t.Fatal("not offline")}
 if e=os.Rename(root+"-offline",root);e!=nil{t.Fatal(e)}
 write(filepath.Join(dir,"a.mp4"))
 if s:=scan();s.Changed!=1||s.Missing!=0||s.Added!=0{t.Fatal(s)}
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 if _,e=walk(ctx,root);e==nil{t.Fatal("cancel ignored")}
 s:=l.sessions[token];s.until=time.Now().Add(-time.Minute);l.sessions[token]=s
 l.Lock();_,e=l.scan(token,root);l.Unlock();if e==nil{t.Fatal("expired")}
}
