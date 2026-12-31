package main

import (
    "database/sql"
    "encoding/json"
    "net/http"
    "os"
    "path/filepath"
    "slices"
    "strings"

    c "github.com/xiechgui/Kollection/internal/catalog"
    "golang.org/x/sys/windows"
)

// Session only. The caller selects an existing path, never a command or arguments.
func fileDesktop(db *sql.DB,route string,r *http.Request)(any,error){
    if route=="preferences/disks"{
        names:=map[string]string{}
        if r.Method=="GET"{
            var raw string
            if e:=db.QueryRow("SELECT COALESCE((SELECT value FROM preferences WHERE key='disks'),'{}')").Scan(&raw);e!=nil{return nil,e}
            if json.Unmarshal([]byte(raw),&names)!=nil{return nil,invalid}
            return names,nil
        }
        if r.Method!="POST"||body(r,&names)!=nil||names==nil||len(names)>1024{return nil,invalid}
        for k,v:=range names{
            if k==""||len(k)>512||len(v)>256{return nil,invalid}
        }
        raw,_:=json.Marshal(names)
        _,e:=db.Exec("INSERT OR REPLACE INTO preferences VALUES('disks',?)",string(raw))
        return names,e
    }
    var a struct{ID string `json:"id"`; Path string `json:"path"`}
    if r.Method!="POST"||body(r,&a)!=nil||a.ID==""||!canOpen(a.Path){return nil,invalid}
    plugins,e:=installed(db)
    if e!=nil{return nil,e}
    item,e:=c.Get(db,a.ID)
    if e!=nil{return nil,e}
    for _,p:=range plugins{
        if p.FileImport==nil||p.FileImport.Kind!="index"{continue}
        fields:=p.Mapping["file"].Fields
        for _,x:=range item.Values[fields["locations"]]{
            var loc struct{Path,State string; Size int64}
            if json.Unmarshal([]byte(x.Text),&loc)!=nil||loc.Path!=a.Path||loc.State!="正常"{continue}
            s,e:=os.Lstat(a.Path)
            if e!=nil||!s.Mode().IsRegular()||s.Size()!=loc.Size{return nil,c.Missing}
            target,e:=windows.UTF16PtrFromString(a.Path)
            if e!=nil{return nil,invalid}
            verb,_:=windows.UTF16PtrFromString("open")
            if e=windows.ShellExecute(0,verb,target,nil,nil,windows.SW_SHOWNORMAL);e!=nil{return nil,c.Missing}
            return map[string]bool{"ok":true},nil
        }
    }
    return nil,c.Missing
}

func canOpen(path string)bool{
    if !filepath.IsLocal(filepath.Base(path))||!filepath.IsAbs(path)||len(filepath.VolumeName(path))!=2||
        filepath.Clean(path)!=path||strings.ContainsAny(path[2:],":\x00\r\n\""){return false}
    return slices.Contains(strings.Fields(".png .jpg .jpeg .webp .gif .bmp .mp4 .m4v .mkv .avi .mov .webm .wmv .flv .ts .m2ts .mpg .mpeg .mp3 .flac .wav .ogg .m4a .txt .pdf"),strings.ToLower(filepath.Ext(path)))
}
