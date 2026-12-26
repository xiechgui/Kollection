package main
import "testing"

func TestWebIdentity(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 for _,pair:=range [][2]string{
  {"https://youtu.be/ABC?t=4","https://www.youtube.com/watch?v=ABC&list=a"},
  {"https://www.pixiv.net/en/artworks/42","https://pixiv.net/artworks/42"},
  {"https://www.bilibili.com/video/BV0123?spm=x","https://m.bilibili.com/video/BV0123/"},
  {"https://www.artstation.com/artwork/id","https://artstation.com/projects/id"},
 }{
  for i,u:=range pair{
   r:=Request{Item:Item{Title:"demo",Tags:"网页",Fields:[]Field{{"来源链接","文本",u}}}}
   dup,e:=importOne(l.public,r);if e!=nil||dup!=(i==1){t.Fatal(i,u,dup,e)}
   if i==1&&save(l.public,r.Item)==nil{t.Fatal("duplicate bypass")}
  }
 }
 for _,u:=range []string{"https://www.pixiv.net/users/42","https://youtu.be/abc","https://notyoutube.com/watch?v=ABC"}{
  if h,e:=findWeb(l.public,u);e!=nil||h.ID!=0{t.Fatal(h,e)}
 }
 extCall(t,l,"",Request{Op:"lookupWeb",Value:"https://youtu.be/ABC"},403)
 extCall(t,l,"",Request{Op:"lookupWeb",Public:true,Value:"https://youtu.be/ABC"},200)
}
