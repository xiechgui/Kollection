package main

import (
    "testing"
    "os"
    "fmt"
    "path/filepath"
    "golang.org/x/sys/windows"
)

func TestFileOpenRestrictedToCanonicalMediaPaths(t *testing.T){
    for _,p:=range []string{`C:\Movies\电影.mp4`,`D:\示例\a.PNG`,`E:\demo.txt`}{
        if !canOpen(p){t.Errorf("expected local data file %q",p)}
    }
    for _,p:=range []string{"",`a.mp4`,`\\server\dir\a.jpg`,`\\?\C:\a.jpg`,`C:\a.txt.exe`,
        `C:\a.url`,`C:\link.lnk`,`C:\a.cmd`,`C:\a.exe:part.mp4`,`D:\dir\..\a.jpg`,`C:\NUL.png`}{
        if canOpen(p){t.Errorf("unexpected path allowed %q",p)}
    }
}

func TestFileIdentityBeforeOpening(t *testing.T){
    path:=filepath.Join(t.TempDir(),"a.txt")
    if e:=os.WriteFile(path,[]byte("old"),0600);e!=nil{t.Fatal(e)}
    f,e:=os.Open(path);if e!=nil{t.Fatal(e)}
    var info windows.ByHandleFileInformation
    if e=windows.GetFileInformationByHandle(windows.Handle(f.Fd()),&info);e!=nil{t.Fatal(e)}
    f.Close()
    sig:=fmt.Sprintf("%d:%d:%d:3:%d",info.VolumeSerialNumber,uint64(info.FileIndexHigh)<<32|uint64(info.FileIndexLow),info.CreationTime.Nanoseconds(),info.LastWriteTime.Nanoseconds())
    vol:=filepath.VolumeName(path)+"\\"
    h,e:=checkedFile(path,vol,sig);if e!=nil{t.Fatal(e)}
    windows.CloseHandle(h)
    if _,e=checkedFile(path,"different",sig);e==nil{t.Fatal("another volume")}
    if e=os.Rename(path,path+".old");e!=nil{t.Fatal(e)}
    if e=os.WriteFile(path,[]byte("new"),0600);e!=nil{t.Fatal(e)}
    if _,e=checkedFile(path,vol,sig);e==nil{t.Fatal("another file")}
}
