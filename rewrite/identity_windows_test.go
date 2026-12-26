package main
import "testing"

func TestWebIdentity(t *testing.T){
 l,e:=newLibrary(t.TempDir());if e!=nil{t.Fatal(e)};defer l.public.Close()
 work:=WebID{"sample","work","42"}
 user:=WebID{"sample","creator","42"}
 a:=Item{Title:"Demo",Tags:"网页",Fields:[]Field{{"来源链接","文本","https://EXAMPLE.org:443/42"}},External:[]WebID{work,{"mirror","work","a"}}}
 if e=save(l.public,a);e!=nil{t.Fatal(e)}
 if h,e:=findWeb(l.public,"https://example.org/42");e!=nil||h.ID==0{t.Fatal(h,e)}
 if h,e:=findWeb(l.public,"https://example.org/42?version=2");e!=nil||h.ID!=0{t.Fatal(h,e)}
 a.Fields=nil
 if save(l.public,a)==nil{t.Fatal("duplicate accepted")}
 a.External=[]WebID{user}
 if e=save(l.public,a);e!=nil{t.Fatal(e)}
 var out Result
 if e=collect(l.public,false,Request{Focus:1},&out);e!=nil||len(out.Items)!=1||len(out.Items[0].External)!=2{t.Fatal(e)}
 if h,e:=lookupID(l.public,work);e!=nil||h.ID!=1{t.Fatal(h,e)}
 extCall(t,l,"",Request{Op:"lookupWeb",Value:"https://example.org/42"},403)
 extCall(t,l,"",Request{Op:"lookupWeb",Public:true,Provider:"sample",Kind:"work",Code:"42"},200)
}
