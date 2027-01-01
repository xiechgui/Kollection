package main

import (
    "database/sql"
    "encoding/json"
    "net/http"
    "os"
    "fmt"
    "math/big"
    "unsafe"
    "path/filepath"
    "slices"
    "strings"

    c "github.com/xiechgui/Kollection/internal/catalog"
    "golang.org/x/sys/windows"
)

// Session only. The caller selects an existing path, never a command or arguments.
func fileDesktop(db *sql.DB,route string,r *http.Request)(any,error){
    if route=="files/page"{return filePage(db,r)}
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
            var loc struct{Path,State,Vol,Sig string; Size int64}
            if json.Unmarshal([]byte(x.Text),&loc)!=nil||loc.Path!=a.Path||loc.State!="正常"{continue}
            s,e:=os.Lstat(a.Path)
            if e!=nil||!s.Mode().IsRegular()||s.Size()!=loc.Size{return nil,c.Missing}
            handle,e:=checkedFile(a.Path,loc.Vol,loc.Sig)
            if e!=nil{return nil,errRescan}
            defer windows.CloseHandle(handle)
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

var errRescan=fmt.Errorf("file identity changed")

// Keep a non-delete-sharing handle through ShellExecute. The signature format
// matches Python's Windows stat, including the modern 128-bit file identifier.
func checkedFile(path,vol,sig string)(windows.Handle,error){
    name,e:=windows.UTF16PtrFromString(path)
    if e!=nil{return 0,e}
    h,e:=windows.CreateFile(name,windows.FILE_READ_ATTRIBUTES,windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,nil,windows.OPEN_EXISTING,windows.FILE_FLAG_OPEN_REPARSE_POINT,0)
    if e!=nil{return 0,e}
    ok:=false
    defer func(){if !ok{windows.CloseHandle(h)}}()
    var st windows.ByHandleFileInformation
    if windows.GetFileInformationByHandle(h,&st)!=nil||st.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT!=0{return 0,errRescan}
    drive:=filepath.VolumeName(path)+"\\"
    if !strings.EqualFold(vol,drive){
        root,_:=windows.UTF16PtrFromString(drive)
        var buf [128]uint16
        getName:=windows.NewLazySystemDLL("kernel32.dll").NewProc("GetVolumeNameForVolumeMountPointW")
        found,_,_:=getName.Call(uintptr(unsafe.Pointer(root)),uintptr(unsafe.Pointer(&buf[0])),uintptr(len(buf)))
        if found==0||
            !strings.EqualFold(vol,windows.UTF16ToString(buf[:])){return 0,errRescan}
    }
    size:=uint64(st.FileSizeHigh)<<32|uint64(st.FileSizeLow)
    suffix:=fmt.Sprintf(":%d:%d:%d",st.CreationTime.Nanoseconds(),size,st.LastWriteTime.Nanoseconds())
    ino:=uint64(st.FileIndexHigh)<<32|uint64(st.FileIndexLow)
    ok=ino!=0&&sig==fmt.Sprintf("%d:%d",st.VolumeSerialNumber,ino)+suffix
    var id struct{Volume,Low,High uint64}
    if !ok&&windows.GetFileInformationByHandleEx(h,18,(*byte)(unsafe.Pointer(&id)),uint32(unsafe.Sizeof(id)))==nil{
        n:=new(big.Int).SetUint64(id.High)
        n.Lsh(n,64).Add(n,new(big.Int).SetUint64(id.Low))
        ok=n.Sign()!=0&&sig==fmt.Sprintf("%d:%s",id.Volume,n.String())+suffix
    }
    if !ok{return 0,errRescan}
    return h,nil
}
