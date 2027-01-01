package main

import (
    "database/sql"
    "encoding/base64"
    "encoding/json"
    "errors"
    "net/http"
    "slices"
    "strings"
    "unsafe"

    "golang.org/x/sys/windows"
    c "github.com/xiechgui/Kollection/internal/catalog"
    cfg "github.com/xiechgui/Kollection/internal/settings"
)

// Profiles belong to one database. Replacing an approval must not cascade.
const profilesDDL = `CREATE TABLE IF NOT EXISTS plugin_profiles(
    plugin TEXT NOT NULL, id TEXT NOT NULL, name TEXT COLLATE NOCASE NOT NULL,
    revision INTEGER NOT NULL, definition TEXT NOT NULL, data TEXT NOT NULL,
    PRIMARY KEY(plugin,id), UNIQUE(plugin,name)
);`

var errProfile=errors.New("plugin profile changed")
var errSecret=errors.New("plugin credential unavailable")

type launchOptions struct {
    Plan bool `json:"plan,omitempty"`
    Profile string `json:"profile,omitempty"`
    Revision int `json:"profileRevision,omitempty"`
    Step cfg.Values `json:"stepOverrides,omitempty"`
    Overrides cfg.Values `json:"overrides,omitempty"`
}
type resolvedSettings struct {
    derived []string
    values cfg.Values
    redact []string
}
type profileData struct {
    Values cfg.Values `json:"values"`
    Protected map[string]string `json:"protected"`
}
type profileView struct {
    ID string `json:"id"`
    Name string `json:"name"`
    Revision int `json:"revision"`
    Values cfg.Values `json:"values"`
    Configured []string `json:"configured"`
    Outdated bool `json:"outdated"`
}

func protectValue(value string, encrypt bool)(string,error){
    data:=[]byte(value)
    if !encrypt {
        var err error
        data,err=base64.StdEncoding.DecodeString(value)
        if err!=nil{return "",errSecret}
    }
    if len(data)==0{return "",errSecret}
    in:=windows.DataBlob{Size:uint32(len(data)),Data:&data[0]}
    var out windows.DataBlob
    var err error
    if encrypt {
        err=windows.CryptProtectData(&in,nil,nil,0,nil,windows.CRYPTPROTECT_UI_FORBIDDEN,&out)
    }else{
        err=windows.CryptUnprotectData(&in,nil,nil,0,nil,windows.CRYPTPROTECT_UI_FORBIDDEN,&out)
    }
    if err!=nil{return "",errSecret}
    defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
    buf:=unsafe.Slice(out.Data,out.Size)
    defer clear(buf)
    if encrypt{return base64.StdEncoding.EncodeToString(buf),nil}
    return string(buf),nil
}

func loadProfile(db *sql.DB,p *candidate,id string,revision int)(profileData,error){
    d:=profileData{Values:cfg.Values{},Protected:map[string]string{}}
    if id=="" && revision==0{return d,nil}
    if id=="" || revision<1{return d,errProfile}
    var raw []byte
    err:=db.QueryRow("SELECT data FROM plugin_profiles WHERE plugin=? AND id=? AND revision=? AND definition=?",p.ID,id,revision,p.definition).Scan(&raw)
    if err==sql.ErrNoRows{return d,errProfile}
    if err!=nil{return d,err}
    if strictJSON(raw,&d)!=nil || d.Values==nil || d.Protected==nil{return d,invalid}
    return d,nil
}

func (p *candidate) resolve(db *sql.DB,a launchOptions)(resolvedSettings,error){
    var out resolvedSettings
    d,e:=loadProfile(db,p,a.Profile,a.Revision)
    if e!=nil{return out,e}
    secrets:=map[string]string{}
    for k,v:=range d.Protected {
        s,e:=protectValue(v,false)
        if e!=nil{return out,e}
        secrets[k]=s
        out.redact=append(out.redact,s)
    }
    // Mask longer values first when one credential is a prefix of another.
    slices.SortFunc(out.redact,func(a,b string)int{return len(b)-len(a)})
    out.values,e=p.fields.Resolve(secrets,d.Values,a.Step,a.Overrides)
    if e!=nil{return out,e}
    for k,v:=range out.values {
        if p.fields[k].Type=="path" && v!="" && !validLocator("local",v.(string)){return out,cfg.ErrInvalid}
    }
    return out,nil
}

func listProfiles(db *sql.DB,p *candidate)([]profileView,error){
    rows,e:=db.Query("SELECT id,name,revision,definition,data FROM plugin_profiles WHERE plugin=? ORDER BY name",p.ID)
    if e!=nil{return nil,e}
    defer rows.Close()
    result:=[]profileView{}
    for rows.Next(){
        var v profileView
        var raw []byte
        var definition string
        if e=rows.Scan(&v.ID,&v.Name,&v.Revision,&definition,&raw);e!=nil{return nil,e}
        v.Outdated=definition!=p.definition
        v.Values=cfg.Values{}
        v.Configured=[]string{}
        if !v.Outdated {
            var d profileData
            if strictJSON(raw,&d)!=nil{return nil,invalid}
            for k,x:=range d.Values {
                if f,ok:=p.fields[k];ok && f.Type!="password"{v.Values[k]=x}
            }
            for k:=range d.Protected {v.Configured=append(v.Configured,k)}
            slices.Sort(v.Configured)
        }
        result=append(result,v)
    }
    return result,rows.Err()
}

func profiles(db *sql.DB,dir,id string,r *http.Request)(any,error){
    p,e:=readPackage(dir,id)
    if e!=nil || p.Settings==nil{return nil,errReview}
    var fingerprint string
    if db.QueryRow("SELECT fingerprint FROM installed_plugins WHERE id=?",id).Scan(&fingerprint)!=nil || fingerprint!=p.Fingerprint{return nil,errReview}
    if r.Method=="GET"{return listProfiles(db,p)}
    if r.Method!="POST"{return nil,c.Missing}
    var a struct{
        Op string `json:"op"`
        Fingerprint string `json:"fingerprint"`
        ID string `json:"id"`
        Revision int `json:"revision"`
        Name string `json:"name"`
        Values cfg.Values `json:"values"`
    }
    if body(r,&a)!=nil{return nil,invalid}
    if a.Fingerprint!=fingerprint{return nil,errReview}
    if a.Op=="delete"{
        res,e:=db.Exec("DELETE FROM plugin_profiles WHERE plugin=? AND id=? AND revision=?",id,a.ID,a.Revision)
        if e!=nil{return nil,e}
        if n,_:=res.RowsAffected();n!=1{return nil,errProfile}
        return map[string]bool{"ok":true},nil
    }
    a.Name=strings.TrimSpace(a.Name)
    if a.Op!="save" || a.Name=="" || len([]rune(a.Name))>64 || strings.ContainsAny(a.Name,"\x00\n\r"){return nil,invalid}
    d,e:=loadProfile(db,p,a.ID,a.Revision)
    if e!=nil{return nil,e}
    // Replace public fields. Omitted passwords survive edits and null erases one.
    d.Values=cfg.Values{}
    present:=map[string]string{}
    for k,v:=range a.Values {
        f,ok:=p.fields[k]
        if !ok{return nil,cfg.ErrInvalid}
        if f.Type!="password" {
            if !f.Accepts(v) || f.Type=="path" && v!="" && !validLocator("local",v.(string)){return nil,cfg.ErrInvalid}
            d.Values[k]=v
        }else if v==nil {
            delete(d.Protected,k)
        }else{
            if !f.Accepts(v){return nil,cfg.ErrInvalid}
            d.Protected[k],e=protectValue(v.(string),true)
            if e!=nil{return nil,e}
        }
    }
    for k:=range d.Protected {present[k]="configured"}
    if _,e=p.fields.Resolve(present,d.Values);e!=nil{return nil,e}
    var count int
    if e=db.QueryRow("SELECT COUNT(*) FROM plugin_profiles WHERE plugin=? AND name=? AND id<>?",id,a.Name,a.ID).Scan(&count);e!=nil{return nil,e}
    if count!=0{return nil,c.Duplicate}
    raw,e:=json.Marshal(d)
    if e!=nil{return nil,e}
    if a.ID==""{
        if e=db.QueryRow("SELECT COUNT(*) FROM plugin_profiles WHERE plugin=?",id).Scan(&count);e!=nil{return nil,e}
        if count>=64{return nil,cfg.ErrInvalid}
        a.ID=randomKey(16)
        _,e=db.Exec("INSERT INTO plugin_profiles VALUES(?,?,?,1,?,?)",id,a.ID,a.Name,p.definition,string(raw))
    }else{
        var res sql.Result
        res,e=db.Exec("UPDATE plugin_profiles SET name=?,data=?,revision=revision+1 WHERE plugin=? AND id=? AND revision=?",a.Name,string(raw),id,a.ID,a.Revision)
        if e==nil {if n,_:=res.RowsAffected();n!=1{return nil,errProfile}}
    }
    if e!=nil{return nil,e}
    return map[string]any{"id":a.ID,"revision":a.Revision+1},nil
}
