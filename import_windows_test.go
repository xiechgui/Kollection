package main
import("testing";"os";"path/filepath";"context")
func TestImportSources(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)}
 db:=l.public;defer db.Close()
 dir:=t.TempDir();path:=filepath.Join(dir,"example.mp4")
 if e=os.WriteFile(path,[]byte("test"),0600);e!=nil{t.Fatal(e)}
 folder,e:=listReferences(context.Background(),dir)
 if e!=nil||len(folder.Files)!=1||folder.Files[0].Bytes!=4{t.Fatal(folder,e)}
 ref:=Request{Item:Item{Title:"example",Tags:"视频/本地"},Files:[]Asset{{Path:path}}}
 text:=Request{Item:Item{Title:"book",Tags:"笔记"},Files:[]Asset{{Name:"book.md",Data:[]byte("sample")}}}
 site:=Request{Item:Item{Title:"demo",Tags:"网页",Fields:[]Field{{"来源链接","文本","https://example.org/x"}}}}
 for _,r:=range []Request{ref,text,site}{
  for n:=0;n<2;n++{dup,err:=importOne(db,r);if err!=nil||dup!=(n==1){t.Fatal(err,dup,n)}}
 }
 site.Item.Fields[0].Value="javascript:alert(1)"
 if _,e=importOne(db,site);e==nil{t.Fatal("unsafe URL")}
 var n int
 if e=db.QueryRow("SELECT count(*) FROM assets WHERE path<>'' AND data IS NOT NULL").Scan(&n);e!=nil||n!=0{t.Fatal(n,e)}
 var o Result
 if e=collect(db,false,Request{},&o);e!=nil||o.Total!=3{t.Fatal(e,o.Total)}
}
