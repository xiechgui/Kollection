package main

import (
    "bytes"
    "database/sql"
    "errors"
    "image"
    _ "image/gif"
    "image/jpeg"
    _ "image/png"
    "net/http"
    "net/url"
    "path/filepath"
    "strconv"
    "strings"
    "time"

    c "github.com/xiechgui/Kollection/internal/catalog"
)

const maxAttachment=16<<20
const resourceDDL=`CREATE TABLE IF NOT EXISTS resources(
    id TEXT PRIMARY KEY NOT NULL,
    item TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    name TEXT NOT NULL,
    locator TEXT NOT NULL,
    mime TEXT NOT NULL,
    size INTEGER NOT NULL,
    cover INTEGER NOT NULL DEFAULT 0,
    content BLOB, thumb BLOB
);
CREATE INDEX IF NOT EXISTS item_resources ON resources(item);
CREATE UNIQUE INDEX IF NOT EXISTS item_cover ON resources(item) WHERE cover=1;`
type resourceInfo struct{
    ID string `json:"id"`
    Kind string `json:"kind"`
    Name string `json:"name"`
    Locator string `json:"locator"`
    Mime string `json:"mime"`
    Size int `json:"size"`
    Cover bool `json:"cover"`
    Image bool `json:"image"`
}
type resourceBytes struct{Data []byte; Mime string}
type upload struct{Name string; Data,Thumb []byte; Mime string}
var errUpload=errors.New("upload")
var uploadSlots=make(chan struct{},2)

func cleanLabel(s string)bool{
    return strings.TrimSpace(s)!=""&&len([]rune(s))<=255&&!strings.ContainsAny(s,"\x00\r\n")
}
// Never open user-supplied paths or fetch URLs. Only explicitly uploaded
// bytes can be read back through the content endpoint.
func validLocator(kind,value string)bool{
    if value==""||len(value)>8192||strings.ContainsAny(value,"\x00\r\n\t"){return false}
    switch kind{
    case "web":
        u,e:=url.Parse(value)
        return e==nil&&(u.Scheme=="http"||u.Scheme=="https")&&u.Hostname()!=""&&u.User==nil&&!strings.Contains(value,"\\")
    case "local":
        return filepath.IsAbs(value)&&!strings.HasPrefix(value,`\\.`)&&!strings.HasPrefix(value,`\\?`)
    }
    return false
}
func thumbnail(data []byte)[]byte{
    cfg,_,e:=image.DecodeConfig(bytes.NewReader(data))
    if e!=nil||cfg.Width<1||cfg.Height<1||cfg.Width>16384||cfg.Height>16384||cfg.Width*cfg.Height>24000000{return nil}
    src,_,e:=image.Decode(bytes.NewReader(data))
    if e!=nil{return nil}
    b:=src.Bounds()
    if b.Dx()<1||b.Dy()<1{return nil}
    longest:=max(192,b.Dx(),b.Dy())
    w,h:=max(1,b.Dx()*192/longest),max(1,b.Dy()*192/longest)
    dst:=image.NewRGBA(image.Rect(0,0,w,h))
    for y:=0;y<h;y++{
        for x:=0;x<w;x++{
            dst.Set(x,y,src.At(b.Min.X+x*b.Dx()/w,b.Min.Y+y*b.Dy()/h))
        }
    }
    var out bytes.Buffer
    if jpeg.Encode(&out,dst,&jpeg.Options{Quality:85})!=nil{return nil}
    return out.Bytes()
}
func readUpload(r *http.Request)(*upload,error){
    name,e:=url.PathUnescape(r.Header.Get("X-File-Name"))
    if e!=nil||!cleanLabel(name)||strings.ContainsAny(name,`\/:`)||name=="."||name==".."{return nil,invalid}
    data,e:=limited(r.Body,maxAttachment)
    if e!=nil||len(data)==0{return nil,errUpload}
    mime:=http.DetectContentType(data)
    u:=&upload{Name:name,Data:data,Mime:mime}
    if mime=="image/jpeg"||mime=="image/png"||mime=="image/gif"{u.Thumb=thumbnail(data)}
    return u,nil
}
func listResources(db *sql.DB,item string)(any,error){
    var rev int64
    if e:=db.QueryRow("SELECT revision FROM items WHERE id=?",item).Scan(&rev);e!=nil{return nil,c.Missing}
    rows,e:=db.Query("SELECT id,kind,name,locator,mime,size,cover,thumb IS NOT NULL FROM resources WHERE item=? ORDER BY cover DESC,rowid DESC",item)
    if e!=nil{return nil,e}
    defer rows.Close()
    out:=[]resourceInfo{}
    for rows.Next(){
        var v resourceInfo
        if e=rows.Scan(&v.ID,&v.Kind,&v.Name,&v.Locator,&v.Mime,&v.Size,&v.Cover,&v.Image);e!=nil{return nil,e}
        out=append(out,v)
    }
    return map[string]any{"resources":out,"revision":rev},rows.Err()
}
func resources(db *sql.DB,path string,r *http.Request,g *lease,file *upload)(any,error){
    parts:=strings.Split(path,"/")
    if len(parts)<2||len(parts)>3||parts[1]==""{return nil,c.Missing}
    item,id:=parts[1],""
    if len(parts)==3{id=parts[2];if id==""{return nil,invalid}}
    method:=r.Method
    if method=="GET"||path=="resources/covers"&&method=="POST"{
        if !g.may("resource.read"){return nil,forbidden}
        if method=="POST"{
            var input struct{Items []string `json:"items"`}
            if body(r,&input)!=nil||len(input.Items)>50{return nil,invalid}
            out:=map[string][]byte{}
            for _,key:=range input.Items{
                var data []byte
                e:=db.QueryRow(`SELECT thumb FROM resources WHERE item=? AND cover=1
                  UNION ALL SELECT thumb FROM previews WHERE item=?
                  UNION ALL SELECT thumb FROM (
                    SELECT COALESCE(r.thumb,p.thumb) AS thumb FROM entries e
                    JOIN field_options f ON f.property=e.property AND f.cover=1
                    LEFT JOIN previews p ON p.item=e.target
                    LEFT JOIN resources r ON r.item=e.target AND r.cover=1
                    WHERE e.item=? AND (p.thumb IS NOT NULL OR r.thumb IS NOT NULL)
                    ORDER BY f.rowid,e.position LIMIT 1
                  ) LIMIT 1`,key,key,key).Scan(&data)
                if e==nil{out[key]=data}else if e!=sql.ErrNoRows{return nil,e}
            }
            return out,nil
        }
        if id==""{return listResources(db,item)}
        if id!="content"{return nil,c.Missing}
        var data resourceBytes
        if e:=db.QueryRow("SELECT content,mime FROM resources WHERE id=? AND kind='attachment'",item).Scan(&data.Data,&data.Mime);e!=nil{return nil,c.Missing}
        return data,nil
    }
    if method=="DELETE"&&id!="preview"{
        if !g.may("resource.delete"){return nil,forbidden}
    }else if !g.may("resource.write"){return nil,forbidden}
    rev,e:=strconv.ParseInt(r.Header.Get("X-Revision"),10,64)
    if e!=nil||rev<1{return nil,invalid}
    tx,e:=db.Begin()
    if e!=nil{return nil,e}
    defer tx.Rollback()
    var current int64
    if e=tx.QueryRow("SELECT revision FROM items WHERE id=?",item).Scan(&current);e!=nil{return nil,c.Missing}
    if rev!=current{return nil,c.Conflict}
    if id=="preview"&&(method=="PUT"||method=="DELETE"){
        if method=="PUT"{
            if file==nil||len(file.Thumb)==0{return nil,invalid}
            _,e=tx.Exec("INSERT OR REPLACE INTO previews VALUES(?,?)",item,file.Thumb)
        }else{_,e=tx.Exec("DELETE FROM previews WHERE item=?",item)}
        if e!=nil{return nil,e}
        return map[string]bool{"ok":true},tx.Commit()
    }
    action:="resource.added"
    switch{
    case id==""&&(method=="POST"||method=="PUT"):
        var v resourceInfo
        var data,thumb []byte
        if method=="PUT"{
            if file==nil{return nil,invalid}
            data,thumb=file.Data,file.Thumb
            v=resourceInfo{Kind:"attachment",Name:file.Name,Size:len(data),Mime:file.Mime}
        }else{
            var link struct{Kind string `json:"kind"`; Name string `json:"name"`; Locator string `json:"locator"`}
            if body(r,&link)!=nil{return nil,invalid}
            v.Kind,v.Locator,v.Name=link.Kind,strings.TrimSpace(link.Locator),strings.TrimSpace(link.Name)
            if !validLocator(v.Kind,v.Locator){return nil,invalid}
            if v.Name==""{
                if v.Kind=="local"{v.Name=filepath.Base(v.Locator)}else{u,_:=url.Parse(v.Locator);v.Name=u.Hostname()}
            }
            if !cleanLabel(v.Name){return nil,invalid}
            var n int
            if e=tx.QueryRow("SELECT count(*) FROM resources WHERE item=? AND kind=? AND locator=?",item,v.Kind,v.Locator).Scan(&n);e!=nil{return nil,e}
            if n>0{return nil,c.Duplicate}
        }
        id=randomKey(16)
        _,e=tx.Exec("INSERT INTO resources(id,item,kind,name,locator,mime,size,content,thumb) VALUES(?,?,?,?,?,?,?,?,?)",id,item,v.Kind,v.Name,v.Locator,v.Mime,v.Size,data,thumb)
    case id!=""&&method=="PATCH":
        var patch struct{Name *string `json:"name"`; Cover *bool `json:"cover"`}
        if body(r,&patch)!=nil||patch.Name==nil&&patch.Cover==nil{return nil,invalid}
        var name string
        var cover,image bool
        if e=tx.QueryRow("SELECT name,cover,thumb IS NOT NULL FROM resources WHERE id=? AND item=?",id,item).Scan(&name,&cover,&image);e!=nil{return nil,c.Missing}
        if patch.Name!=nil{name=strings.TrimSpace(*patch.Name);if !cleanLabel(name){return nil,invalid}}
        if patch.Cover!=nil{
            cover=*patch.Cover
            if cover{
                if !image{return nil,invalid}
                if _,e=tx.Exec("UPDATE resources SET cover=0 WHERE item=? AND cover=1",item);e!=nil{return nil,e}
            }
        }
        _,e=tx.Exec("UPDATE resources SET name=?,cover=? WHERE id=? AND item=?",name,cover,id,item)
        action="resource.updated"
    case id!=""&&method=="DELETE":
        result,err:=tx.Exec("DELETE FROM resources WHERE item=? AND id=?",item,id)
        if err!=nil{return nil,err}
        if n,_:=result.RowsAffected();n==0{return nil,c.Missing}
        action="resource.deleted"
    default:return nil,invalid
    }
    if e!=nil{return nil,e}
    now:=time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
    if _,e=tx.Exec("UPDATE items SET updated_at=?,revision=revision+1 WHERE id=?",now,item);e!=nil{return nil,e}
    if _,e=tx.Exec("UPDATE catalog SET revision=revision+1");e!=nil{return nil,e}
    receipt:=&c.Receipt{Results:[]c.Change{{ID:item,Kind:action,Revision:rev+1,Resource:id}}}
    if e=tx.QueryRow("SELECT revision FROM catalog").Scan(&receipt.Revision);e!=nil{return nil,e}
    if e=tx.Commit();e!=nil{return nil,e}
    return receipt,nil
}

// Called under the same library mutex as Execute, including batch preflight.
func allowCascade(db *sql.DB,g *lease,b c.Batch)bool{
    if g.may("resource.delete"){return true}
    for _,op:=range b.Operations{
        if op.Op=="item.delete"{
            var found bool
            if db.QueryRow("SELECT EXISTS(SELECT 1 FROM resources WHERE item=?)",op.ID).Scan(&found)!=nil||found{return false}
        }
    }
    return true
}
