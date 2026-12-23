package main
import (
 "bytes"
 "context"
 "image"
 "image/jpeg"
 _ "image/png"
 "time"
)

func thumbnail(data []byte)([]byte,error){
 cfg,_,e:=image.DecodeConfig(bytes.NewReader(data))
 if e!=nil||cfg.Width<1||cfg.Height<1||cfg.Width>12000||cfg.Height>12000||int64(cfg.Width)*int64(cfg.Height)>24000000{return nil,invalid}
 src,_,e:=image.Decode(bytes.NewReader(data));if e!=nil{return nil,e}
 w,h:=cfg.Width,cfg.Height
 if max(w,h)>720{scale:=max(w,h);w=max(1,w*720/scale);h=max(1,h*720/scale)}
 dst:=image.NewRGBA(image.Rect(0,0,w,h))
 for y:=0;y<h;y++{for x:=0;x<w;x++{dst.Set(x,y,src.At(x*cfg.Width/w,y*cfg.Height/h))}}
 var b bytes.Buffer
 e=jpeg.Encode(&b,dst,&jpeg.Options{Quality:86})
 return b.Bytes(),e
}
func(l *Library) cover(token string,r Request)([]byte,error){
 s:=l.sessions[token]
 if r.Op=="cover"{
  var blob []byte
  e:=s.db.QueryRow("SELECT data FROM artwork WHERE item=?",r.Item.ID).Scan(&blob)
  return blob,e
 }
 path,code,e:=sourceFile(s.db,r.Item.ID);if e!=nil{return nil,e}
 var p Provider
 if r.Provider!=""{
  if code!=r.Code{return nil,invalid}
  p,e=provider(r.Provider);if e!=nil{return nil,e}
 }
 l.Unlock()
 var data []byte
 if r.Provider==""{
  data,_,e=sidecar(path,[]string{".jpg",".png",".jpeg","cover.jpg","poster.jpg","folder.jpg","cover.png","poster.png","folder.png"},12<<20)
 }else{data,e=remote(context.Background(),p.Cover,code,12<<20)}
 if e==nil{data,e=thumbnail(data)}
 l.Lock()
 if e!=nil{return nil,e}
 if curr,ok:=l.sessions[token];!ok||!time.Now().Before(curr.until){return nil,invalid}
 _,e=s.db.Exec("INSERT OR REPLACE INTO artwork(item,data) VALUES(?,?)",r.Item.ID,data)
 return data,e
}
