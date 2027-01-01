package main

import (
    "errors"
    "fmt"
    "io/fs"
    "net/http"
    "os"
    "path"
    "path/filepath"
    "strings"
)

// Publishing a complete temporary directory avoids treating a failed copy as
// the user's web directory on the next launch. An existing tree is never merged.
func openWeb(exe string,defaults fs.FS)(*webFiles,error){
    parent:=filepath.Dir(exe)
    dir:=filepath.Join(parent,"web")
    st,err:=os.Lstat(dir)
    if errors.Is(err,fs.ErrNotExist){
        tmp,e:=os.MkdirTemp(parent,".web-init-")
        if e!=nil{return nil,e}
        defer os.RemoveAll(tmp)
        if e=os.CopyFS(tmp,defaults);e!=nil{return nil,e}
        if e=os.Rename(tmp,dir);e!=nil{
            // Another launch may have published its complete tree first.
            if _,check:=os.Lstat(dir);check!=nil{return nil,e}
        }
        st,err=os.Lstat(dir)
    }
    if err!=nil{return nil,err}
    if !st.IsDir()||st.Mode()&os.ModeSymlink!=0{return nil,fmt.Errorf("%s 必须是本地目录",dir)}
    root,err:=os.OpenRoot(dir)
    if err!=nil{return nil,err}
    return &webFiles{root},nil
}

type webFiles struct{*os.Root}

// Read from disk on every request. Do not list a user-supplied directory,
// follow links outside it, or silently substitute embedded files.
func(ui *webFiles) ServeHTTP(w http.ResponseWriter,r *http.Request){
    if r.Method!="GET"&&r.Method!="HEAD"{
        w.Header().Set("Allow","GET, HEAD")
        http.Error(w,"Method not allowed",http.StatusMethodNotAllowed)
        return
    }
    name:=strings.TrimPrefix(r.URL.Path,"/")
    if name==""||strings.HasSuffix(name,"/"){name+="index.html"}
    if !fs.ValidPath(name)||strings.ContainsAny(name,"\\:")||name=="."{
        http.NotFound(w,r)
        return
    }
    file,e:=ui.Open(filepath.FromSlash(name))
    if e!=nil{
        if name=="index.html"{
            http.Error(w,"无法读取 web/index.html。请检查文件，或退出程序并重命名 web 目录后重新启动。",404)
        }else{http.NotFound(w,r)}
        return
    }
    defer file.Close()
    st,e:=file.Stat()
    if e!=nil||!st.Mode().IsRegular(){http.NotFound(w,r);return}
    w.Header().Set("Cache-Control","no-store")
    http.ServeContent(w,r,path.Base(name),st.ModTime(),file)
}
