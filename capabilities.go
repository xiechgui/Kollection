package main

import (
    "database/sql"
    "encoding/json"
    "net/http"
    "strings"

    capdef "github.com/xiechgui/Kollection/internal/capability"
    c "github.com/xiechgui/Kollection/internal/catalog"
)

type invocation struct{
    capdef.Request
    Caller string
    output string
}
type provider struct{
    capdef.Spec
    Plugin string `json:"plugin"`
    Provider string `json:"provider"`
    Fingerprint string `json:"fingerprint"`
    Approval string `json:"approval"`
    Busy bool `json:"busy"`
}

// Sharing is opt-in per approved version and library. A delegated operation
// cannot gain API scopes from the provider or start another delegation.
func (l *Library) canDelegate(g *lease,key string,p *installation)bool{
    if g==nil{return true}
    if !p.Shared||!validScopes(p.Approved,g.Permissions){return false}
    for id,run:=range l.running{
        if run.key==key&&(id==p.ID||run.task.Capability!=""){return false}
    }
    return true
}

func (l *Library) discover(db *sql.DB,dir,key string,g *lease,r *http.Request)(any,error){
    if !g.may("capability.read"){return nil,forbidden}
    inv,e:=l.catalogPlugins(db,dir)
    if e!=nil{return nil,e}
    out:=[]provider{}
    q:=r.URL.Query()
    for _,p:=range inv.Packages{
        old:=p.Installed
        if old==nil||old.NeedsMapping||p.Available==nil||old.Fingerprint!=p.Available.Fingerprint||
            !l.canDelegate(g,key,old){continue}
        for _,d:=range p.Available.Capabilities{
            if v:=q.Get("id");v!=""&&d.ID!=v{continue}
            if v:=q.Get("input");v!=""&&d.Input!=v{continue}
            if v:=q.Get("output");v!=""&&d.Output!=v{continue}
            if v:=q.Get("host");v!=""&&(d.Input!="url"||strings.ContainsAny(v,"/:?#@\\")||!d.Accepts("https://"+v+"/")){continue}
            out=append(out,provider{d,p.ID,old.Name,old.Fingerprint,configID(old.Fingerprint,old.Approved,old.Mapping),p.Running})
        }
    }
    return out,nil
}

func safeOutput(x any,key string,redact []string,depth int)bool{
    if depth>12{return false}
    switch v:=x.(type){
    case string:return maskOutput(v,key,redact)==v
    case []any:
        for _,item:=range v{if !safeOutput(item,key,redact,depth+1){return false}}
    case map[string]any:
        for k,item:=range v{
            if maskOutput(k,key,redact)!=k||!safeOutput(item,key,redact,depth+1){return false}
        }
    }
    return true
}

// The provider submits exactly one bounded object. Keep it private until
// the process exits successfully so failed and cancelled runs publish nothing.
func (l *Library) submitResult(key string,r *http.Request)(any,error){
    for _,run:=range l.running{
        if run.key!=key||run.task.Capability==""{continue}
        if run.pending!=nil{return nil,errInUse}
        var obj map[string]any
        if body(r,&obj)!=nil||obj==nil||!safeOutput(obj,key,run.redact,0){return nil,invalid}
        raw,e:=json.Marshal(obj)
        if e!=nil||len(raw)>32<<10{return nil,invalid}
        run.pending=raw
        return map[string]bool{"ok":true},nil
    }
    return nil,forbidden
}

func (l *Library) capabilities(db *sql.DB,dir,key,path string,r *http.Request,g *lease)(any,error){
    if path=="capabilities"&&r.Method=="GET"{return l.discover(db,dir,key,g,r)}
    if path=="capabilities/result"&&r.Method=="POST"{return l.submitResult(key,r)}
    if !g.may("capability.invoke"){return nil,forbidden}
    if path=="capabilities/invoke"&&r.Method=="POST"{
        var in struct{
            launchOptions
            Plugin string `json:"plugin"`
            Fingerprint string `json:"fingerprint"`
            Approval string `json:"approval"`
            ID string `json:"id"`
            Value string `json:"value"`
        }
        if body(r,&in)!=nil||!packageID.MatchString(in.Plugin)||in.ID==""{return nil,invalid}
        all,e:=installed(db)
        if e!=nil{return nil,e}
        p:=all[in.Plugin]
        if p==nil||!l.canDelegate(g,key,p){return nil,forbidden}
        if p.Fingerprint!=in.Fingerprint||in.Approval!=configID(p.Fingerprint,p.Approved,p.Mapping){return nil,errReview}
        call:=&invocation{Request:capdef.Request{ID:in.ID,Value:in.Value}}
        owner:=key
        if g!=nil{
            if in.Profile!=""||in.Revision!=0||len(in.Step)+len(in.Overrides)>0{return nil,forbidden}
            owner,call.Caller=g.owner,g.ID
        }
        a:=pluginAction{Fingerprint:p.Fingerprint,Permissions:p.Approved,Mapping:p.Mapping,call:call,launchOptions:in.launchOptions}
        if e=l.changePlugin(db,dir,"http://"+r.Host+"/api/v1",owner,p.ID,"start",a);e!=nil{return nil,e}
        return map[string]string{"id":l.running[p.ID].task.ID},nil
    }
    if r.Method!="GET"||!strings.HasPrefix(path,"capabilities/"){return nil,c.Missing}
    id:=strings.TrimPrefix(path,"capabilities/")
    var t task
    var raw []byte
    if e:=db.QueryRow("SELECT snapshot FROM tasks WHERE id=?",id).Scan(&raw);e!=nil{return nil,c.Missing}
    if strictJSON(raw,&t)!=nil||t.Capability==""||g!=nil&&g.ID!=t.Caller{return nil,c.Missing}
    if run:=l.running[t.Plugin];run!=nil&&run.task.ID==id{
        t=*run.task
    }else if t.Ended==nil{t.Status="interrupted"}
    return map[string]any{"id":t.ID,"status":t.Status,"output":t.Output,"result":t.Result},nil
}
