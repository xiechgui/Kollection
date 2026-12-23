package main
import("bytes";"testing";"image";"image/png";"image/jpeg")
func TestCover(t *testing.T){
 var b bytes.Buffer
 if e:=png.Encode(&b,image.NewRGBA(image.Rect(0,0,1000,500)));e!=nil{t.Fatal(e)}
 data,e:=thumbnail(b.Bytes());if e!=nil{t.Fatal(e)}
 c,e:=jpeg.DecodeConfig(bytes.NewReader(data));if e!=nil||c.Width!=720||c.Height!=360{t.Fatal(c,e)}
 if _,e=thumbnail([]byte("bad"));e==nil{t.Fatal("invalid image")}
}
