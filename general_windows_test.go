package main

import (
 "bytes"
 "encoding/base64"
 "encoding/json"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestGeneralCollection(t *testing.T){
 l,err:=newLibrary(t.TempDir());if err!=nil{t.Fatal(err)}
 defer l.public.Close()
 token,err:=l.unlock("fixture-only-secret",true);if err!=nil{t.Fatal(err)}
 defer l.lock(token)
 call:=func(r Request,session string,status int)[]byte{
  t.Helper()
  body,_:=json.Marshal(r)
  req:=httptest.NewRequest("POST","http://localhost/api",bytes.NewReader(body))
  req.Header.Set("Origin","http://localhost");req.Header.Set("Content-Type","application/json");req.Header.Set("X-Session",session)
  rec:=httptest.NewRecorder()
  l.api(rec,req)
  if rec.Code!=status{t.Fatalf("%s status %d, want %d",r.Op,rec.Code,status)}
  return rec.Body.Bytes()
 }
 pic,err:=base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
 if err!=nil{t.Fatal(err)}
 call(Request{Op:"add",Item:Item{Title:"Example Artist",Tags:"人物/画师"}},"",204)
 call(Request{Op:"add",Item:Item{Title:"Example Secret",Private:true,Tags:"人物/画师"},Image:pic},token,204)
 call(Request{Op:"add",Item:Item{Title:"Example Work",Tags:"图片/插画",Fields:[]Field{{"平台","文本","Demo"},{"系列","文本","Sample"}},Links:[]Link{{Role:"画师",Target:1}}},Image:pic},"",204)
 call(Request{Op:"add",Item:Item{Title:"Bad"},Image:[]byte("not a picture")},"",409)
 call(Request{Op:"add",Item:Item{Title:"Draft",Tags:"写作",Note:strings.Repeat("文",26000)}},"",204)
 call(Request{Op:"picture",Focus:1},"",403)
 call(Request{Op:"picture",Public:true,Focus:1},token,404)
 if !bytes.Equal(call(Request{Op:"picture",Focus:1},token,200),pic)||!bytes.Equal(call(Request{Op:"picture",Public:true,Focus:2},"",200),pic){t.Fatal("lost original")}
 call(Request{Op:"cover",Item:Item{ID:2},Public:true},"",200)
 call(Request{Op:"targets",Query:"Example"},"",403)
 if b:=string(call(Request{Op:"targets",Public:true,Query:"Example",Focus:2},token,200));strings.Contains(b,"Secret")||strings.Contains(b,"Work")||!strings.Contains(b,"Artist"){t.Fatal("target scope")}
 call(Request{Op:"detail",Focus:1},"",403)
 if b:=string(call(Request{Op:"detail",Public:true,Focus:1},token,200));strings.Contains(b,"Secret")||!strings.Contains(b,"Example Work"){t.Fatal("incoming links")}
 var found Result
 json.Unmarshal(call(Request{Op:"list",Criteria:Criteria{Role:"画师",FieldName:"平台",FieldValue:"dem"}},"",200),&found)
 if found.Total!=1||found.Items[0].PictureBytes!=int64(len(pic))||!found.Items[0].HasCover{t.Fatal("archive or filters")}
 var wrong Result
 json.Unmarshal(call(Request{Op:"list",Criteria:Criteria{FieldName:"平台",FieldValue:"Sample"}},"",200),&wrong)
 if wrong.Total!=0{t.Fatal("cross-field matches")}
 call(Request{Op:"personal",Public:true,Focus:1,Item:Item{Profile:Personal{Favorite:true}}},"",204)
 clone,err:=newLibrary(t.TempDir());if err!=nil{t.Fatal(err)};defer clone.public.Close()
 if err=copyLibrary(l.public,clone.public);err!=nil{t.Fatal(err)}
 var raw []byte
 if err=clone.public.QueryRow("SELECT original FROM pictures WHERE item=2").Scan(&raw);err!=nil||!bytes.Equal(pic,raw){t.Fatal("image backup",err)}
}
