package main

import (
    "bytes"
    "encoding/json"
    "image"
    "image/png"
    "net/http/httptest"
    "strconv"
    "strings"
    "testing"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

func TestResourceIsolationAndLifetime(t *testing.T){
    s,key:=apiTest(t)
    result:=func(raw string)c.Change{
        t.Helper()
        var v c.Receipt
        if json.Unmarshal([]byte(raw),&v)!=nil||len(v.Results)!=1{t.Fatal(raw)}
        return v.Results[0]
    }
    item:=result(call(t,s,key,"POST","items",`{"name":"书"}`,200)).ID
    path:="resources/"+item
    for _,bad:=range []string{"file:///secret","javascript:alert(1)","https://a:b@example.org/","data:text/html,x"}{
        call(t,s,key,"POST",path,`{"kind":"web","locator":"`+bad+`"}`,400,"1")
    }
    call(t,s,key,"POST",path,`{"kind":"local","locator":"relative.txt"}`,400,"1")
    local:=result(call(t,s,key,"POST",path,`{"kind":"local","locator":"D:/书/原件.pdf"}`,200,"1"))
    call(t,s,key,"GET","resources/"+local.Resource+"/content","",404)
    call(t,s,key,"PATCH",path+"/"+local.Resource,`{"cover":true}`,400,"2")
    web:=`{"kind":"web","locator":"https://example.org/path"}`
    call(t,s,key,"POST",path,web,409,"1")
    call(t,s,key,"POST",path,web,200,"2")
    call(t,s,key,"POST",path,web,409,"3")
    var imageData bytes.Buffer
    if e:=png.Encode(&imageData,image.NewRGBA(image.Rect(0,0,6,4)));e!=nil{t.Fatal(e)}
    uploadFile:=func(rev int)string{
        r:=httptest.NewRequest("PUT","http://localhost/api/v1/"+path,bytes.NewReader(imageData.Bytes()))
        r.Header.Set("X-File-Name","test.png")
        r.Header.Set("X-Revision",strconv.Itoa(rev))
        r.Header.Set("X-Session",key)
        w:=httptest.NewRecorder()
        s.v1(w,r)
        if w.Code!=200{t.Fatal(w.Code,w.Body.String())}
        return result(w.Body.String()).Resource
    }
    a:=uploadFile(3)
    call(t,s,key,"PATCH",path+"/"+a,`{"cover":true}`,200,"4")
    b:=uploadFile(5)
    call(t,s,key,"PATCH",path+"/"+b,`{"cover":true}`,200,"6")
    if strings.Count(call(t,s,key,"GET",path,"",200),`"cover":true`)!=1{t.Fatal("one cover")}
    if !strings.Contains(call(t,s,key,"POST","resources/covers",`{"items":["`+item+`"]}`,200),item){t.Fatal("thumbnail")}
    plain,_:=grantFor(t,s,key,"item.read")
    pluginCall(t,s,plain,"GET",path,"",403)
    pluginCall(t,s,plain,"GET","resources/"+a+"/content","",403)
    pluginCall(t,s,plain,"PUT",path,"bad",403)
    deleter,_:=grantFor(t,s,key,"item.delete")
    pluginCall(t,s,deleter,"DELETE","items/"+item,"",403)
    pluginCall(t,s,deleter,"POST","commands",`{"atomic":true,"operations":[{"op":"item.delete","id":"`+item+`","revision":7}]}`,403)
    reader,_:=grantFor(t,s,key,"resource.read")
    pluginCall(t,s,reader,"DELETE",path+"/"+b,"",403)
    pluginCall(t,s,reader,"POST",path,web,403)
    if pluginCall(t,s,reader,"GET","resources/"+a+"/content","",200)!=imageData.String(){t.Fatal("content")}
    call(t,s,"","PUT","libraries/public/encryption",`{"password":"sample-passphrase-1234","encrypted":true}`,200)
    key=shelfOpen(t,s,"public","sample-passphrase-1234")
    if call(t,s,key,"GET","resources/"+b+"/content","",200)!=imageData.String(){t.Fatal("encrypted content")}
    var other Book
    if json.Unmarshal([]byte(call(t,s,"","POST","libraries",`{"name":"B"}`,200)),&other)!=nil{t.Fatal("create")}
    call(t,s,shelfOpen(t,s,other.ID,""),"GET","resources/"+b+"/content","",404)
    call(t,s,key,"DELETE",path+"/"+b,"",200,"7")
    call(t,s,key,"GET","resources/"+b+"/content","",404)
    call(t,s,key,"DELETE","items/"+item,"",200,"8")
    call(t,s,key,"GET","resources/"+a+"/content","",404)
}
