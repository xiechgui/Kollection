package main

import (
    "bytes"
    "encoding/json"
    "image"
    "image/png"
    "net/http/httptest"
    "strings"
    "testing"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

func TestFileViewsAndReferencedPreview(t *testing.T){
    s,key:=apiTest(t)
    raw:=call(t,s,key,"POST","commands",`{"atomic":true,"revision":0,"operations":[
      {"op":"tag.create","tag":{"name":"文件"},"as":"file"},
      {"op":"tag.create","tag":{"name":"图片文件","parent":"$file"},"as":"image"},
      {"op":"tag.create","tag":{"name":"作品"},"as":"work"},
      {"op":"property.create","property":{"name":"修改时间","owner":"$file","kind":"datetime","mode":"single","readOnly":true},"as":"modified"},
      {"op":"property.create","property":{"name":"封面","owner":"$work","kind":"reference","mode":"single","target":"$image","cover":true},"as":"cover"},
      {"op":"item.create","name":"图1","tags":["$image"],"values":{"$modified":[{"text":"2026-12-27T12:30:00+08:00"}]},"as":"first"},
      {"op":"item.create","name":"图2","tags":["$image"]},
      {"op":"item.create","name":"图集","tags":["$work"],"values":{"$cover":[{"target":"$first"}]},"as":"album"}
    ]}`,200)
    var v c.Receipt
    if json.Unmarshal([]byte(raw),&v)!=nil{t.Fatal("receipt")}
    ids:=map[string]string{}
    for _,x:=range v.Results{ids[x.Alias]=x.ID}
    if !strings.Contains(call(t,s,key,"GET","schema","",200),`"readOnly":true`){t.Fatal("read only flag")}
    if !strings.Contains(call(t,s,key,"GET","items/"+ids["first"],"",200),"04:30:00.000000000Z"){t.Fatal("UTC")}
    raw=call(t,s,key,"POST","query",`{"where":{"and":[{"tag":"`+ids["file"]+`","includeChildren":true},{"unreferenced":true}]}}`,200)
    if !strings.Contains(raw,"图2")||strings.Contains(raw,"图1"){t.Fatal(raw)}
    var data bytes.Buffer
    png.Encode(&data,image.NewRGBA(image.Rect(0,0,3,4)))
    req:=httptest.NewRequest("PUT","http://localhost/api/v1/resources/"+ids["first"]+"/preview",&data)
    req.Header.Set("X-File-Name","image.png")
    req.Header.Set("X-Revision","1")
    req.Header.Set("X-Session",key)
    res:=httptest.NewRecorder()
    s.v1(res,req)
    if res.Code!=200{t.Fatal(res.Body.String())}
    body:=`{"items":["`+ids["album"]+`"]}`
    if !strings.Contains(call(t,s,key,"POST","resources/covers",body,200),ids["album"]){t.Fatal("no cover")}
    call(t,s,key,"DELETE","resources/"+ids["first"]+"/preview","",200,"1")
    if strings.Contains(call(t,s,key,"POST","resources/covers",body,200),ids["album"]){t.Fatal("stale cover")}
    call(t,s,key,"POST","preferences/view",`{"view":"@free"}`,200)
    if !strings.Contains(call(t,s,key,"GET","preferences/view","",200),"@free"){t.Fatal("preference")}
}
