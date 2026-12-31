package main

import (
    "encoding/json"
    "errors"
    "io/fs"
    "os"
    "path/filepath"
    "strings"
    "syscall"
)

// Archive managers may preserve the inner folder, rename it after the ZIP,
// or put it inside another folder. The manifest, not either name, owns the ID.
type packageIndex struct {
    paths map[string][]string
    issues []string
}

func isReparse(info os.FileInfo)bool{
    attr,ok:=info.Sys().(*syscall.Win32FileAttributeData)
    return info.Mode()&os.ModeSymlink!=0 || ok && attr.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT!=0
}

func packageDirectory(root *os.Root,folder string)bool{
    if !filepath.IsLocal(folder)||!fs.ValidPath(filepath.ToSlash(folder)){return false}
    parts:=strings.Split(filepath.ToSlash(folder),"/")
    if len(parts)>2{return false}
    path:=""
    for _,part:=range parts{
        if strings.HasPrefix(part,".")||part=="__MACOSX"{return false}
        path=filepath.Join(path,part)
        st,e:=root.Lstat(path)
        if e!=nil||!st.IsDir()||isReparse(st){return false}
    }
    return true
}

func (index packageIndex) load(dir,id string)(*candidate,error){
    paths:=index.paths[id]
    if len(paths)!=1{return nil,invalid}
    return readPackageAt(dir,paths[0],id)
}

// Read just the bounded identity first. The full validator handles dependencies,
// settings, exact manifest bytes and code only for an unambiguous ID.
func (index *packageIndex) identify(root *os.Root,folder string)bool{
    path:=filepath.Join(folder,"plugin.json")
    st,e:=root.Lstat(path)
    if errors.Is(e,fs.ErrNotExist){return false}
    if e==nil&&st.Mode().IsRegular()&&!isReparse(st)&&st.Size()<=16<<10{
        file,err:=root.Open(path)
        if err==nil{
            raw,err:=limited(file,16<<10)
            file.Close()
            var header struct{ID string `json:"id"`}
            if err==nil&&json.Unmarshal(raw,&header)==nil&&packageID.MatchString(header.ID){
                index.paths[header.ID]=append(index.paths[header.ID],folder)
                return true
            }
        }
    }
    index.issues=append(index.issues,folder+" · 无法读取 plugin.json 或插件 ID 无效")
    return true
}

func discoverPackages(dir string)(packageIndex,error){
    index:=packageIndex{paths:map[string][]string{}}
    root,e:=os.OpenRoot(dir)
    if errors.Is(e,fs.ErrNotExist){return index,nil}
    if e!=nil{return index,e}
    defer root.Close()
    entries,e:=os.ReadDir(dir)
    if e!=nil{return index,e}
    for _,entry:=range entries{
        folder:=entry.Name()
        if !entry.IsDir()||!packageDirectory(root,folder){continue}
        if index.identify(root,folder){continue}
        // A wrapper may contain the ID folder. Never recursively scan a plugin.
        parent,err:=root.Open(folder)
        if err!=nil{
            index.issues=append(index.issues,folder+" · 无法打开插件目录")
            continue
        }
        children,err:=parent.ReadDir(-1)
        parent.Close()
        if err!=nil{
            index.issues=append(index.issues,folder+" · 无法读取插件目录")
            continue
        }
        found:=false
        for _,child:=range children{
            sub:=filepath.Join(folder,child.Name())
            if child.IsDir()&&packageDirectory(root,sub)&&index.identify(root,sub){found=true}
        }
        if !found{
            index.issues=append(index.issues,folder+" · 未找到 plugin.json，请检查插件是否已解压到该目录或其下一层")
        }
    }
    return index,nil
}
