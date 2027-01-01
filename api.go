package main

import (
    "bytes"
    "crypto/subtle"
    _ "embed"
    "io"
    "database/sql"
    "encoding/json"
    "errors"
    "net/http"
    "path/filepath"
    "strconv"
    "strings"
    "time"

    cfg "github.com/xiechgui/Kollection/internal/settings"
    c "github.com/xiechgui/Kollection/internal/catalog"
)

//go:embed openapi.json
var spec []byte

func reply(w http.ResponseWriter,status int,data any){
    w.Header().Set("Content-Type","application/json; charset=utf-8")
    w.WriteHeader(status)
    if status!=204{json.NewEncoder(w).Encode(data)}
}
func problem(w http.ResponseWriter,e error){
    status,code,msg:=500,"internal","数据库操作失败"
    switch e{
    case errFlow:status,code,msg=400,"workflow","请检查工作流名称、输入、条件和步骤引用"
    case errFlowBusy:status,code,msg=409,"workflow_busy","当前库已有工作流在执行，请先完成或取消"
    case errRescan:status,code,msg=409,"rescan","磁盘或文件已变化，请重新扫描后再打开"
    case errUpload:status,code,msg=413,"upload","附件不能为空，单个文件最大 16 MiB"
    case errMapping:status,code,msg=409,"mapping","字段映射缺失或不兼容，请重新选择当前库的标签和属性"
    case errPython:status,code,msg=409,"python","找不到 Python 3，请设置 KOLLECTION_PYTHON 或安装到 PATH"
    case errStartup:status,code,msg=409,"launch","插件进程启动失败，检查 Python 3 路径和系统权限"
    case errProfile:status,code,msg=409,"profile","配置已更新、已删除或不适用于当前版本，请重新选择配置"
    case cfg.ErrInvalid:status,code,msg=400,"settings","插件设置无效，请检查必填项、绝对路径及参数范围"
    case errSecret:status,code,msg=409,"secret","无法使用当前 Windows 账户读取或保存密钥，请重新填写"
    case errReview:status,code,msg=409,"review","插件内容或权限有变化，请重新扫描并确认"
    case invalid,c.Invalid:status,code,msg=400,"invalid",c.Invalid.Error()
    case c.Conflict:status,code,msg=409,"conflict",c.Conflict.Error()
    case c.Duplicate,errDuplicate:status,code,msg=409,"duplicate",c.Duplicate.Error()
    case c.InUse:status,code,msg=409,"in_use",c.InUse.Error()
    case c.Missing:status,code,msg=404,"missing",c.Missing.Error()
    case errCredentials:status,code,msg=403,"password","密码错误或无法打开库"
    case errInUse:status,code,msg=409,"busy","当前库不可用"
    case forbidden:status,code,msg=403,"forbidden","会话已关闭或没有访问权限"
    }
    reply(w,status,map[string]string{"code":code,"message":msg})
}
var forbidden=errors.New("forbidden")

func body(r *http.Request,out any)error{
    if strings.Split(r.Header.Get("Content-Type"),";")[0]!="application/json"{return invalid}
    data,e:=limited(r.Body,2<<20)
    if e!=nil{return invalid}
    return strictJSON(data,out)
}

func(s *Shelf) v1(w http.ResponseWriter,r *http.Request){
    origin:=r.Header.Get("Origin")
    if origin!=""&&origin!="http://"+r.Host{
        problem(w,forbidden);return
    }
    path,ok:=strings.CutPrefix(r.URL.Path,"/api/v1/")
    if !ok{problem(w,c.Missing);return}
    if path=="sdk/kollection.py"&&r.Method=="GET"{
        w.Header().Set("Content-Type","application/octet-stream")
        w.Header().Set("Content-Disposition","attachment; filename=kollection.py")
        io.WriteString(w,sdk)
        return
    }
    if path=="openapi.json"&&r.Method=="GET"{reply(w,200,json.RawMessage(spec));return}
    if path=="libraries"||strings.HasPrefix(path,"libraries/"){
        desktop:=r.Header.Get("X-Desktop-Key")
        if desktop==""||subtle.ConstantTimeCompare([]byte(desktop),[]byte(s.desktopKey))!=1||
            r.Header.Get("Authorization")!=""||r.Header.Get("X-Session")!=""{
            problem(w,forbidden);return
        }
        s.manage(w,r,path)
        return
    }
    if r.Method=="POST"||r.Method=="PATCH"{
        raw,e:=limited(r.Body,2<<20)
        if e!=nil{problem(w,invalid);return}
        r.Body=io.NopCloser(bytes.NewReader(raw))
    }
    token:=r.Header.Get("X-Session")
    auth:=r.Header.Get("Authorization")
    if auth!=""{
        if token!=""||!strings.HasPrefix(auth,"Bearer "){problem(w,forbidden);return}
        token=strings.TrimPrefix(auth,"Bearer ")
    }
    id,_,ok:=strings.Cut(token,".")
    s.Lock()
    b:=s.find(id)
    s.Unlock()
    if !ok||b==nil{problem(w,forbidden);return}
    l:=b.app
    l.Lock()
    sess,g,ok:=l.access(token)
    if !ok||(auth!="")!=(g!=nil){
        if !ok{if g!=nil{l.revoke(token)}else{l.lock(token)}}
        l.Unlock()
        problem(w,forbidden);return
    }
    var scan *packageScan
    if path=="plugins"&&r.Method=="GET"&&g==nil{
        l.Unlock()
        var scanErr error
        scan,scanErr=scanPackages(filepath.Join(s.root,"plugins"))
        if scanErr!=nil{problem(w,scanErr);return}
        l.Lock()
        sess,g,ok=l.access(token)
        if !ok||g!=nil{l.Unlock();problem(w,forbidden);return}
    }
    var file *upload
    if r.Method=="PUT"&&strings.HasPrefix(path,"resources/"){
        l.Unlock()
        if !g.may("resource.write"){problem(w,forbidden);return}
        select{case uploadSlots<-struct{}{}:defer func(){<-uploadSlots}()
        default:problem(w,errInUse);return}
        var e error
        file,e=readUpload(r)
        if e!=nil{problem(w,e);return}
        l.Lock()
        sess,g,ok=l.access(token)
        if !ok||(auth!="")!=(g!=nil){l.Unlock();problem(w,forbidden);return}
    }
    if path=="events"&&r.Method=="GET"{
        if !g.may("events.subscribe"){l.Unlock();problem(w,forbidden);return}
        l.listen(w,r,token,sess)
        return
    }
    if path=="lock"&&r.Method=="POST"{
        if g!=nil{l.Unlock();problem(w,forbidden);return}
        l.lock(token)
        l.Unlock()
        reply(w,204,nil);return
    }
    if g==nil&&!(r.Method=="GET"&&(strings.HasPrefix(path,"plugins")||path=="tasks")){
        sess.until=time.Now().Add(idle)
        if !b.Encrypted&&!b.Hidden{sess.until=time.Now().Add(24*time.Hour)}
        l.sessions[token]=sess
        w.Header().Set("X-Idle-Until",strconv.FormatInt(sess.until.UnixMilli(),10))
    }
    var result any
    var err error
    func(){
        defer l.Unlock()
        switch {
        case path=="activity"&&r.Method=="POST"&&g==nil:
            result=map[string]bool{"ok":true}
        case path=="workflows"||strings.HasPrefix(path,"workflows/"):
            if g!=nil{err=forbidden;break}
            result,err=l.workflows(sess.db,filepath.Join(s.root,"plugins"),token,path,r)
        case path=="capabilities"||strings.HasPrefix(path,"capabilities/"):
            result,err=l.capabilities(sess.db,filepath.Join(s.root,"plugins"),token,path,r,g)
        case path=="preferences/disks"||path=="files/open"||path=="files/page":
            if g!=nil{err=forbidden;break}
            result,err=fileDesktop(sess.db,path,r)
        case path=="preferences/view":
            if g!=nil{err=forbidden;break}
            var pref struct{View string `json:"view"`}
            switch r.Method{
            case "GET":
                err=sess.db.QueryRow("SELECT COALESCE((SELECT value FROM preferences WHERE key='view'),'')").Scan(&pref.View)
            case "POST":
                if body(r,&pref)!=nil||len(pref.View)>100{err=invalid;break}
                _,err=sess.db.Exec("INSERT OR REPLACE INTO preferences VALUES('view',?)",pref.View)
            default:err=c.Missing
            }
            result=pref
        case strings.HasPrefix(path,"resources/"):
            result,err=resources(sess.db,path,r,g,file)
        case path=="tasks"||strings.HasPrefix(path,"tasks/"):
            result,err=l.tasks(sess.db,filepath.Join(s.root,"plugins"),token,path,r,g)
        case scan!=nil:
            result,err=l.inventoryFrom(sess.db,filepath.Join(s.root,"plugins"),scan)
        case path=="plugins"||strings.HasPrefix(path,"plugins/"):
            if g!=nil{err=forbidden}else{
                result,err=l.plugins(sess.db,filepath.Join(s.root,"plugins"),token,path,r)
            }
        case path=="credentials"||strings.HasPrefix(path,"credentials/"):
            if g!=nil{err=forbidden}else{result,err=l.credentials(r,token,path)}
        default:
            result,err=resource(sess.db,r,path,g)
        }
        if err==nil{
            if receipt,ok:=result.(*c.Receipt);ok{
                source:=r.Header.Get("X-Kollection-Client")
                if g!=nil{source="plugin:"+g.ID}
                l.invalidateBindings(receipt.Results)
                l.publish(receipt,source)
            }
        }
    }()
    if err!=nil{problem(w,err);return}
    if file,ok:=result.(resourceBytes);ok{
        w.Header().Set("Content-Type",file.Mime)
        w.Header().Set("Content-Disposition","attachment")
        w.Header().Set("X-Content-Type-Options","nosniff")
        w.Header().Set("Cache-Control","no-store")
        w.Write(file.Data)
        return
    }
    reply(w,200,result)
}

type bookInput struct{
    Name string `json:"name"`
    Password string `json:"password"`
    OldPassword string `json:"oldPassword"`
    Hidden bool `json:"hidden"`
    Encrypted bool `json:"encrypted"`
}
func(s *Shelf) manage(w http.ResponseWriter,r *http.Request,path string){
    parts:=strings.Split(path,"/")
    var data bookInput
    if r.Method!="GET"&&body(r,&data)!=nil{problem(w,invalid);return}
    in:=bookRequest{Name:data.Name,Password:data.Password,OldPassword:data.OldPassword,Hidden:data.Hidden,
        Encrypted:data.Encrypted,Reveal:r.URL.Query().Get("reveal")=="true"}
    if len(parts)>1{in.ID=parts[1]}
    switch{
    case len(parts)==1&&r.Method=="GET":in.Op="list"
    case len(parts)==1&&r.Method=="POST":in.Op="create"
    case len(parts)==2&&r.Method=="PUT":in.Op="edit"
    case len(parts)==3&&parts[2]=="unlock"&&r.Method=="POST":in.Op="open"
    case len(parts)==3&&parts[2]=="encryption"&&r.Method=="PUT":in.Op="encrypt"
    default:problem(w,c.Missing);return
    }
    s.Lock()
    defer s.Unlock()
    result,e:=s.apply(in,false)
    if e!=nil{problem(w,e);return}
    reply(w,200,result)
}

func resource(db *sql.DB,r *http.Request,path string,g *lease)(any,error){
    method:=r.Method
    root,id,_:=strings.Cut(path,"/")
    if strings.Contains(id,"/")||path!=root&&id==""{return nil,c.Missing}
    if method=="GET"{
        if root=="items"&&!g.may("item.read"){return nil,forbidden}
        if root!="items"&&!g.may("schema.read"){return nil,forbidden}
        switch path{
        case "schema":return c.Describe(db)
        case "items":
            q:=c.Query{Cursor:r.URL.Query().Get("cursor")}
            if x:=r.URL.Query().Get("limit");x!=""{
                n,e:=strconv.Atoi(x)
                if e!=nil{return nil,invalid}
                q.Limit=n
            }
            return c.QueryItems(db,q)
        }
        if root=="items"&&id!=""{return c.Get(db,id)}
        if root=="tags"||root=="properties"{
            s,e:=c.Describe(db)
            if e!=nil{return nil,e}
            if root=="tags"{
                if id==""{return s.Tags,nil}
                for _,t:=range s.Tags{if t.ID==id{return t,nil}}
            }else{
                if id==""{return s.Properties,nil}
                for _,p:=range s.Properties{if p.ID==id{return p,nil}}
            }
        }
        return nil,c.Missing
    }
    if path=="query"&&method=="POST"{
        if !g.may("item.read"){return nil,forbidden}
        var q c.Query
        if body(r,&q)!=nil{return nil,invalid}
        return c.QueryItems(db,q)
    }
    if path=="commands"&&method=="POST"{
        var b c.Batch
        if body(r,&b)!=nil{return nil,invalid}
        if !g.authorize(b)||!allowCascade(db,g,b){return nil,forbidden}
        return c.Execute(db,b)
    }
    op:=c.Operation{ID:id}
    batch:=c.Batch{Atomic:true}
    kind:=map[string]string{"items":"item","tags":"tag","properties":"property"}[root]
    if kind==""{return nil,c.Missing}
    if x:=r.Header.Get("X-Revision");x!=""{
        v,e:=strconv.ParseInt(x,10,64)
        if e!=nil{return nil,invalid}
        if kind=="item"&&method=="DELETE"{op.Revision=v}else{batch.Revision=&v}
    }
    switch{
    case method=="POST"&&id=="":
        op.Op=kind+".create"
        var dst any=&op.Changes
        if kind=="tag"{op.Tag=new(c.Tag);dst=op.Tag}
        if kind=="property"{op.Property=new(c.Property);dst=op.Property}
        if body(r,dst)!=nil{return nil,invalid}
    case method=="PATCH"&&id!="":
        if kind=="item"{
            op.Op="item.update"
            if body(r,&op.Changes)!=nil{return nil,invalid}
        }else{
            var rename struct{Name string `json:"name"`}
            if body(r,&rename)!=nil{return nil,invalid}
            op.Op=kind+".rename"
            op.Name=&rename.Name
        }
    case method=="DELETE"&&id!="":op.Op=kind+".delete"
    default:return nil,c.Missing
    }
    batch.Operations=[]c.Operation{op}
    if !g.authorize(batch)||!allowCascade(db,g,batch){return nil,forbidden}
    return c.Execute(db,batch)
}
