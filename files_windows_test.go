package main

import "testing"

func TestFileOpenRestrictedToCanonicalMediaPaths(t *testing.T){
    for _,p:=range []string{`C:\Movies\电影.mp4`,`D:\示例\a.PNG`,`E:\demo.txt`}{
        if !canOpen(p){t.Errorf("expected local data file %q",p)}
    }
    for _,p:=range []string{"",`a.mp4`,`\\server\dir\a.jpg`,`\\?\C:\a.jpg`,`C:\a.txt.exe`,
        `C:\a.url`,`C:\link.lnk`,`C:\a.cmd`,`C:\a.exe:part.mp4`,`D:\dir\..\a.jpg`,`C:\NUL.png`}{
        if canOpen(p){t.Errorf("unexpected path allowed %q",p)}
    }
}
