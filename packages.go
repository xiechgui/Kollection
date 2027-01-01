package main

import (
    "crypto/sha256"
    "database/sql"
    "io"
    "encoding/hex"
    "encoding/json"
    "errors"
    "io/fs"
    "os"
    "net/http"
    "path/filepath"
    "regexp"
    "slices"
    "strings"
    "time"
    "unicode/utf8"

    capdef "github.com/xiechgui/Kollection/internal/capability"
    cfg "github.com/xiechgui/Kollection/internal/settings"
    c "github.com/xiechgui/Kollection/internal/catalog"
)

const pluginDDL=`CREATE TABLE IF NOT EXISTS installed_plugins (
    id TEXT PRIMARY KEY NOT NULL,
    manifest TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    permissions TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS plugin_mappings (
    plugin TEXT PRIMARY KEY NOT NULL REFERENCES installed_plugins(id) ON DELETE CASCADE,
    data TEXT NOT NULL
);`

// Scan and reference defaults are declared by the external package. IDs
// identify installations only and do not enable built-in implementations.
type referenceDefault struct{
    Name string `json:"name"`
    Mode string `json:"mode"`
    Cover bool `json:"cover"`
    Extras []string `json:"extras"`
}
type importSpec struct{
    Kind string `json:"kind"`
    References []referenceDefault `json:"references"`
}
type manifest struct{
    Capabilities []capdef.Spec `json:"capabilities,omitempty"`
    FileImport *importSpec `json:"fileImport,omitempty"`
    Tools []string `json:"tools,omitempty"`
    Bindings []bindingSpec `json:"bindings,omitempty"`
    ID string `json:"id"`
    Name string `json:"name"`
    Version string `json:"version"`
    Description string `json:"description"`
    Permissions []string `json:"permissions"`
}
type candidate struct{
    Settings *cfg.Definition `json:"settings,omitempty"`
    definition string
    fields cfg.Fields
    manifest
    Fingerprint string `json:"fingerprint"`
    script []byte
    directory string
}
type approvedManifest struct{
    manifest
    AutoStart bool `json:"autoStart,omitempty"`
    Shared bool `json:"shared,omitempty"`
}
type installation struct{
    AutoStart bool `json:"autoStart,omitempty"`
    Shared bool `json:"shared,omitempty"`
    Mapping mapping `json:"mapping,omitempty"`
    NeedsMapping bool `json:"needsMapping,omitempty"`
    candidate
    Approved []string `json:"approved"`
}
type pluginView struct{
    ID string `json:"id"`
    Available *candidate `json:"available,omitempty"`
    Installed *installation `json:"installed,omitempty"`
    Running bool `json:"running"`
}
type inventory struct{
    Packages []pluginView `json:"packages"`
    Issues []string `json:"issues"`
    Python bool `json:"python"`
    Directory string `json:"directory"`
}
type pluginAction struct{
    Repair []string `json:"repair,omitempty"`
    AutoStart bool `json:"autoStart,omitempty"`
    Shared bool `json:"shared,omitempty"`
    call *invocation
    launchOptions
    Scan *scanInput `json:"scan,omitempty"`
    retryOf string
    Mapping mapping `json:"mapping,omitempty"`
    Fingerprint string `json:"fingerprint"`
    Previous string `json:"previous"`
    Permissions []string `json:"permissions"`
}

var packageID=regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")
var errPython=errors.New("python")
var errStartup=errors.New("plugin launch")
var errReview=errors.New("review required")

func validImport(m manifest)bool{
    if m.FileImport==nil{return true}
    if m.FileImport.Kind=="index"{return len(m.Bindings)==1&&m.Bindings[0].Key=="file"&&len(m.FileImport.References)==0}
    if m.FileImport.Kind!="media"||len(m.Bindings)!=2||m.Bindings[0].Key!="file"||m.Bindings[1].Key!="media"||
        len(m.FileImport.References)>16{return false}
    for _,r:=range m.FileImport.References{
        if strings.TrimSpace(r.Name)==""||len([]rune(r.Name))>128||
            !slices.Contains([]string{"single","list","set"},r.Mode)||len(r.Extras)>16{return false}
    }
    return true
}
var toolName=regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,47}[.]exe$")

func readPackage(dir,id string)(*candidate,error){
    if !packageID.MatchString(id){return nil,invalid}
    index,e:=discoverPackages(dir)
    if e!=nil{return nil,e}
    return index.load(dir,id)
}

// The path comes only from directory discovery. Recheck the identity and
// fingerprint on every load, including profile access, start and reload.
func readPackageAt(dir,folder,id string)(*candidate,error){
    if !packageID.MatchString(id)||!filepath.IsLocal(folder){return nil,invalid}
    root,e:=os.OpenRoot(dir)
    if e!=nil{return nil,e}
    defer root.Close()
    if !packageDirectory(root,folder){return nil,invalid}
    open:=func(name string,n int64)(*os.File,error){
        if !fs.ValidPath(name)||filepath.Base(name)!=name{return nil,invalid}
        path:=filepath.Join(folder,name)
        st,e:=root.Lstat(path)
        if e!=nil||!st.Mode().IsRegular()||isReparse(st)||st.Size()>n{return nil,invalid}
        return root.Open(path)
    }
    read:=func(name string,n int64)([]byte,error){
        file,e:=open(name,n)
        if e!=nil{return nil,e}
        defer file.Close()
        return limited(file,n)
    }
    raw,e:=read("plugin.json",16<<10)
    if e!=nil{return nil,e}
    var m manifest
    if strictJSON(raw,&m)!=nil||m.ID!=id||!capdef.Valid(m.Capabilities)||m.FileImport!=nil&&len(m.Capabilities)>0||!validImport(m)||len(m.Tools)>8||!validSpecs(m.Bindings)||!validScopes(m.Permissions,scopes)||
        strings.TrimSpace(m.Name)==""||len([]rune(m.Name))>64||strings.ContainsAny(m.Name+m.Version,"\x00\r\n")||
        strings.TrimSpace(m.Version)==""||len(m.Version)>40||len([]rune(m.Description))>400{return nil,invalid}
    script,e:=read("main.py",512<<10)
    if e!=nil||len(script)==0||!utf8.Valid(script){return nil,invalid}
    h:=sha256.New()
    h.Write(raw)
    h.Write([]byte{0})
    h.Write(script)
    var definition *cfg.Definition
    var digest string
    if _,e=root.Lstat(filepath.Join(folder,"settings.json"));e==nil{
        data,e:=read("settings.json",64<<10)
        if e!=nil||strictJSON(data,&definition)!=nil||definition==nil{return nil,invalid}
        sum:=sha256.Sum256(data)
        digest=hex.EncodeToString(sum[:])
        h.Write([]byte("\x00settings.json\x00"))
        h.Write(sum[:])
    }else if !errors.Is(e,fs.ErrNotExist){return nil,e}
    fields,e:=definition.Compile()
    if e!=nil{return nil,invalid}
    for _,f:=range fields{
        if f.Type=="path"&&f.Default!=nil&&f.Default!=""&&!validLocator("local",f.Default.(string)){return nil,invalid}
    }
    if m.FileImport!=nil && m.FileImport.Kind=="index"{
        if fields["mode"].Type!="enum"||fields["mode"].Default==nil||fields["interval"].Type!="integer"||fields["interval"].Default==nil{return nil,invalid}
        if fields["path"].Type!="path"||!fields["path"].Required{return nil,invalid}
        for _,k:=range []string{"recursive","auto","startup"}{
            if fields[k].Type!="boolean"||fields[k].Default==nil{return nil,invalid}
        }
    }
    for i,name:=range m.Tools{
        if !toolName.MatchString(name)||slices.Contains(m.Tools[:i],name){return nil,invalid}
        tool,e:=open(name,128<<20)
        if e!=nil{return nil,e}
        digest:=sha256.New()
        _,e=io.Copy(digest,tool)
        tool.Close()
        if e!=nil{return nil,e}
        h.Write(digest.Sum(nil))
    }
    location,e:=filepath.Abs(filepath.Join(dir,folder))
    if e!=nil{return nil,e}
    return &candidate{manifest:m,Settings:definition,definition:digest,fields:fields,Fingerprint:hex.EncodeToString(h.Sum(nil)),script:script,directory:location},nil
}

func installed(db *sql.DB)(map[string]*installation,error){
    rows,e:=db.Query(`SELECT p.id,p.manifest,p.fingerprint,p.permissions,COALESCE(m.data,'{}')
        FROM installed_plugins p LEFT JOIN plugin_mappings m ON m.plugin=p.id`)
    if e!=nil{return nil,e}
    defer rows.Close()
    out:=map[string]*installation{}
    for rows.Next(){
        var id string
        var meta,grants,selected []byte
        var p installation
        if e=rows.Scan(&id,&meta,&p.Fingerprint,&grants,&selected);e!=nil{return nil,e}
        var stored approvedManifest
        if json.Unmarshal(meta,&stored)!=nil{return nil,invalid}
        p.manifest,p.Shared,p.AutoStart=stored.manifest,stored.Shared,stored.AutoStart
        if !capdef.Valid(p.Capabilities)||json.Unmarshal(grants,&p.Approved)!=nil||
            json.Unmarshal(selected,&p.Mapping)!=nil||!validSpecs(p.Bindings)||p.ID!=id||!validScopes(p.Approved,p.Permissions){return nil,invalid}
        out[id]=&p
    }
    return out,rows.Err()
}

type packageScan struct{
    index packageIndex
    available map[string]*candidate
}
func scanPackages(dir string)(*packageScan,error){
    index,e:=discoverPackages(dir)
    if e!=nil{return nil,e}
    scan:=&packageScan{index:index,available:map[string]*candidate{}}
    for id:=range index.paths{scan.available[id],_=index.load(dir,id)}
    return scan,nil
}
func(l *Library) catalogPlugins(db *sql.DB,dir string)(inventory,error){
    scan,e:=scanPackages(dir)
    if e!=nil{return inventory{},e}
    return l.inventoryFrom(db,dir,scan)
}
func(l *Library) inventoryFrom(db *sql.DB,dir string,scan *packageScan)(inventory,error){
    out:=inventory{Packages:[]pluginView{},Issues:[]string{},Directory:dir,Python:pythonPath()!=""}
    active,e:=installed(db)
    if e!=nil{return out,e}
    ids:=map[string]bool{}
    schema,e:=c.Definitions(db)
    if e!=nil{return out,e}
    for _,plugin:=range active{
        plugin.NeedsMapping=checkMapping(schema,plugin.Bindings,plugin.Mapping)!=nil
    }
    for id:=range active{ids[id]=true}
    index:=scan.index
    out.Issues=append(out.Issues,index.issues...)
    for id:=range index.paths{ids[id]=true}
    for id:=range ids{
        p:=scan.available[id]
        if p==nil{
            switch paths:=index.paths[id];len(paths){
            case 0: out.Issues=append(out.Issues,id+" · 未找到已安装插件的文件")
            case 1: out.Issues=append(out.Issues,paths[0]+" · 请检查脚本、依赖工具、清单和设置声明")
            default: out.Issues=append(out.Issues,id+" · 多个目录使用同一插件 ID，请只保留一个后重新扫描 · "+strings.Join(paths,"、"))
            }
        }
        if p==nil&&active[id]==nil{continue}
        out.Packages=append(out.Packages,pluginView{id,p,active[id],l.running[id]!=nil})
    }
    slices.Sort(out.Issues)
    slices.SortFunc(out.Packages,func(a,b pluginView)int{return strings.Compare(a.ID,b.ID)})
    return out,nil
}

type logEntry struct{
    At time.Time `json:"at"`
    Level string `json:"level"`
    Text string `json:"text"`
}
func(l *Library) record(id,level,msg string){
    if l.logs==nil{l.logs=map[string][]logEntry{}}
    rows:=append(l.logs[id],logEntry{time.Now().UTC(),level,msg})
    if len(rows)>100{rows=rows[len(rows)-100:]}
    l.logs[id]=rows
}
func(l *Library) stopPlugin(id string){
    if p:=l.running[id];p!=nil{
        l.revoke(p.key)
        l.record(id,"info","已停用，运行凭证已撤销")
    }
}

func(l *Library) changePlugin(db *sql.DB,dir,api,owner,id,op string,a pluginAction)error{
    if !packageID.MatchString(id){return invalid}
    all,e:=installed(db)
    if e!=nil{return e}
    old:=all[id]
    if op=="stop"{l.stopPlugin(id);return nil}
    if op=="uninstall"{
        if old==nil{return c.Missing}
        if old.Fingerprint!=a.Previous{return errReview}
        if _,e=db.Exec("DELETE FROM installed_plugins WHERE id=?",id);e!=nil{return e}
        l.stopPlugin(id)
        delete(l.logs,id)
        return nil
    }
    p,e:=readPackage(dir,id)
    if e!=nil||a.Fingerprint!=p.Fingerprint{return errReview}
    schema,e:=c.Definitions(db)
    if e!=nil{return e}
    if e=checkMapping(schema,p.Bindings,a.Mapping);e!=nil{return e}
    if len(a.Repair)>0&&(op!="approve"||p.FileImport==nil){return invalid}
    repairs:=map[string]mapping{}
    if p.FileImport!=nil{
        file,media:=a.Mapping["file"],a.Mapping["media"]
        if media.Tag==file.Tag||len(a.Permissions)!=len(p.Permissions){return invalid}
        parent:=map[string]string{}
        for _,tag:=range schema.Tags{parent[tag.ID]=tag.Parent}
        tag:=media.Tag
        if p.FileImport.Kind=="index"{tag=file.Tag}
        for tag!=""&&tag!=file.Tag{tag=parent[tag]}
        if tag==""{return errMapping}
        for _,prop:=range schema.Properties{
            if prop.ID==file.Fields["status"]{
                for _,v:=range []string{"正常","丢失","重复","读取失败","待处理","离线"}{if !slices.Contains(prop.Options,v){return errMapping}}
            }
        }
        for _,other:=range all{
            if other.ID==id||other.FileImport==nil{continue}
            if other.Mapping["media"].Tag==media.Tag{return errMapping}
            current:=other.Mapping["file"]
            if sameMapping(mapping{"file":current},mapping{"file":file}){continue}
            // A deleted binding cannot veto a valid repair. Never change a
            // healthy peer or approve code/permissions on another user's behalf.
            if len(other.Bindings)==0||other.Bindings[0].Key!="file"||
                checkMapping(schema,other.Bindings[:1],mapping{"file":current})==nil{return errMapping}
            if !slices.Contains(a.Repair,other.ID){continue}
            if old==nil||current.Tag!=file.Tag||!sameMapping(mapping{"file":old.Mapping["file"]},mapping{"file":current}){return errMapping}
            next:=mapping{"file":file}
            if other.FileImport.Kind=="media"{next["media"]=other.Mapping["media"]}
            if checkMapping(schema,other.Bindings,next)!=nil{return errMapping}
            repairs[other.ID]=next
        }
    }
    switch op{
    case "install","approve":
        if (old==nil)!=(op=="install")||old!=nil&&a.Previous!=old.Fingerprint{return errReview}
        if !validScopes(a.Permissions,p.Permissions)||a.Shared&&len(p.Capabilities)==0{return invalid}
        if a.AutoStart&&(p.FileImport==nil||p.FileImport.Kind!="index"){return invalid}
        if len(repairs)!=len(a.Repair){return errMapping}
        if e=saveApproval(db,p,a,repairs);e!=nil{return e}
        for peer:=range repairs{l.stopPlugin(peer)}
        l.stopPlugin(id)
        l.record(id,"info","已保存授权 · "+p.Version+" · "+strings.Join(a.Permissions,", "))
        return nil
    case "start","reload":
        if old==nil||p.Fingerprint!=old.Fingerprint||!sameMapping(a.Mapping,old.Mapping)||!slices.Equal(a.Permissions,old.Approved){return errReview}
        if l.running[id]!=nil&&op=="start"{return errInUse}
        if a.call!=nil{
            if a.call.Caller!=""&&!old.Shared{return forbidden}
            match:=false
            for _,d:=range p.Capabilities{
                if d.ID==a.call.ID&&d.Accepts(a.call.Value){
                    a.call.Input=d.Input
                    a.call.output=d.Output
                    match=true
                    break
                }
            }
            if !match{return invalid}
        }
        var options resolvedSettings
        if a.Plan{
            if !old.AutoStart||p.FileImport==nil||p.FileImport.Kind!="index"||a.Profile!=""||a.Revision!=0||len(a.Step)+len(a.Overrides)>0{return forbidden}
            profiles,err:=listProfiles(db,p)
            if err!=nil{return err}
            var plans []cfg.Values
            previous:=a.Scan
        a.Scan=&scanInput{Path:"自动启动方案"}
            for _,q:=range profiles{
                if q.Outdated||q.Values["startup"]!=true{continue}
                v,err:=p.resolve(db,launchOptions{Profile:q.ID,Revision:q.Revision})
                if err!=nil{return err}
                a.Scan.Profiles=append(a.Scan.Profiles,planVersion{ID:q.ID,Revision:q.Revision})
            a.Scan.Progress=append(a.Scan.Progress,planProgress{Name:q.Name,State:"pending"})
            plans=append(plans,v.values)
                options.redact=append(options.redact,v.redact...)
                if v.values["mode"]!="手动"{a.Scan.Watch=true}
            }
            // Opening a library with no startup jobs is a no-op. Retrying a task
        // must never silently adopt a different set of directories or rules.
        if a.retryOf!="" && (previous==nil||len(plans)==0||!slices.Equal(previous.Profiles,a.Scan.Profiles)){
            return errProfile
        }
        if len(plans)==0{return nil}
            options.values=cfg.Values{"plans":plans}
        }else{
            options,e=p.resolve(db,a.launchOptions)
            if e!=nil{return e}
            if a.Scan!=nil&&a.retryOf==""{return invalid}
            if p.FileImport!=nil{
                a.Scan=&scanInput{Path:"库内已索引文件"}
                if p.FileImport.Kind=="index"{
                    v:=options.values
                    a.Scan=&scanInput{Path:v["path"].(string),Recursive:v["recursive"].(bool),Watch:v["mode"]!="手动"}
                }
            }else if a.Scan!=nil{return invalid}
        }
        if p.FileImport!=nil&&p.FileImport.Kind=="index"{
            for _,peer:=range all{
                if peer.FileImport==nil||peer.FileImport.Kind!="media"||peer.Mapping["file"].Tag!=a.Mapping["file"].Tag{continue}
                media:=peer.Mapping["media"]
                for _,prop:=range schema.Properties{
                    if prop.ReadOnly&&prop.Owner==media.Tag&&(mapping{"media":media}).uses(prop.ID){
                        options.derived=append(options.derived,prop.ID)
                    }
                }
            }
        }
        if pythonPath()==""{return errPython}
        l.stopPlugin(id)
        if e=l.startPlugin(owner,api,p,old.Approved,old.Mapping,a.retryOf,a.Scan,a.launchOptions,options,a.call);e!=nil{l.record(id,"error","启动失败，请检查 Python 3 环境")}
        return e
    default:return invalid
    }
}

func(l *Library) plugins(db *sql.DB,dir,owner,path string,r *http.Request)(any,error){
    if path=="plugins/status"&&r.Method=="GET"{
        ids:=[]string{}
        for id:=range l.running{ids=append(ids,id)}
        return ids,nil
    }
    if path=="plugins"&&r.Method=="GET"{return l.catalogPlugins(db,dir)}
    parts:=strings.Split(path,"/")
    if len(parts)!=3||!packageID.MatchString(parts[1]){return nil,c.Missing}
    id,op:=parts[1],parts[2]
    if op=="profiles"{return profiles(db,dir,id,r)}
    if op=="logs"&&r.Method=="GET"{
        return append([]logEntry{},l.logs[id]...),nil
    }
    if r.Method!="POST"{return nil,c.Missing}
    var a pluginAction
    if body(r,&a)!=nil{return nil,invalid}
    e:=l.changePlugin(db,dir,"http://"+r.Host+"/api/v1",owner,id,op,a)
    return map[string]bool{"ok":e==nil},e
}
