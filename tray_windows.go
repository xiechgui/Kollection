package main
/*
#cgo LDFLAGS: -lshell32 -ladvapi32 -luser32
#define UNICODE
#define _UNICODE
#include <windows.h>
#include <shellapi.h>
#include <stdlib.h>
#include <wchar.h>
#include <string.h>
static WCHAR baseURL[128];
static NOTIFYICONDATAW iconData;
static int stopping;
static int startMode(int toggle){
 HKEY k;
 if(RegOpenKeyExW(HKEY_CURRENT_USER,L"Software\\Microsoft\\Windows\\CurrentVersion\\Run",0,KEY_QUERY_VALUE|(toggle?KEY_SET_VALUE:0),&k)!=ERROR_SUCCESS)return -1;
 WCHAR exe[1024],cmd[1100],saved[1100];
 DWORD len=GetModuleFileNameW(NULL,exe,1024);
 if(len==0||len>=1024){RegCloseKey(k);return -1;}
 swprintf(cmd,1100,L"\"%ls\" --tray",exe);
 DWORD n=sizeof(saved),type=0;
 LONG result=RegQueryValueExW(k,L"KollectionPreview",0,&type,(BYTE*)saved,&n);
 int active=result==ERROR_SUCCESS&&type==REG_SZ&&n==(wcslen(cmd)+1)*sizeof(WCHAR)&&memcmp(saved,cmd,n)==0;
 if(toggle){
  result=active?RegDeleteValueW(k,L"KollectionPreview"):RegSetValueExW(k,L"KollectionPreview",0,REG_SZ,(BYTE*)cmd,(DWORD)((wcslen(cmd)+1)*sizeof(WCHAR)));
  if(result!=ERROR_SUCCESS)active=-1;
 }
 RegCloseKey(k);return active;
}
static void browseLocal(void){ShellExecuteW(NULL,L"open",baseURL,NULL,NULL,SW_SHOWNORMAL);}
static LRESULT CALLBACK trayProc(HWND h,UINT m,WPARAM w,LPARAM l){
 if(m==WM_APP+2){
  if(l==WM_LBUTTONDBLCLK)browseLocal();
  if(l==WM_RBUTTONUP){
   HMENU menu=CreatePopupMenu();POINT pt;GetCursorPos(&pt);
   AppendMenuW(menu,MF_STRING,1,L"打开拾藏");
   AppendMenuW(menu,MF_STRING|(startMode(0)==1?MF_CHECKED:0),2,L"登录 Windows 时启动");
   AppendMenuW(menu,MF_SEPARATOR,0,NULL);
   AppendMenuW(menu,MF_STRING,3,L"退出拾藏");
   SetForegroundWindow(h);
   int choice=TrackPopupMenu(menu,TPM_RETURNCMD|TPM_RIGHTBUTTON,pt.x,pt.y,0,h,NULL);
   DestroyMenu(menu);
   if(choice==1)browseLocal();
   if(choice==2&&startMode(1)<0)MessageBoxW(h,L"无法修改启动项",L"Kollection",MB_OK);
   if(choice==3){stopping=1;DestroyWindow(h);}
  }
  return 0;
 }
 if(m==WM_DESTROY){Shell_NotifyIconW(NIM_DELETE,&iconData);PostQuitMessage(0);return 0;}
 if(m==RegisterWindowMessageW(L"TaskbarCreated")){Shell_NotifyIconW(NIM_ADD,&iconData);return 0;}
 return DefWindowProcW(h,m,w,l);
}
static int startTray(char* url,int autoOpen){
 MultiByteToWideChar(CP_UTF8,0,url,-1,baseURL,128);
 WNDCLASSW wc={0};wc.lpfnWndProc=trayProc;wc.hInstance=GetModuleHandleW(NULL);wc.lpszClassName=L"KollectionPreviewTray";
 if(!RegisterClassW(&wc))return 0;
 HWND h=CreateWindowExW(0,wc.lpszClassName,L"Kollection",0,0,0,0,0,NULL,NULL,wc.hInstance,NULL);
 if(!h)return 0;
 iconData.cbSize=sizeof(iconData);iconData.hWnd=h;iconData.uID=1;iconData.uFlags=NIF_MESSAGE|NIF_ICON|NIF_TIP;
 iconData.uCallbackMessage=WM_APP+2;iconData.hIcon=LoadIconW(NULL,IDI_APPLICATION);
 lstrcpyW(iconData.szTip,L"Kollection · 拾藏");
 if(!Shell_NotifyIconW(NIM_ADD,&iconData)){DestroyWindow(h);return 0;}
 HWND con=GetConsoleWindow();DWORD processes[2];
 if(con&&GetConsoleProcessList(processes,2)==1)ShowWindow(con,SW_HIDE);
 if(autoOpen)browseLocal();
 MSG msg;while(GetMessageW(&msg,NULL,0,0)>0){TranslateMessage(&msg);DispatchMessageW(&msg);}
 return stopping;
}
*/
import "C"
import("net/http";"unsafe";"runtime")
func desktop(s *http.Server,url string,open bool){
 runtime.LockOSThread();defer runtime.UnlockOSThread()
 ptr:=C.CString(url);defer C.free(unsafe.Pointer(ptr))
 var launch C.int;if open{launch=1}
 if C.startTray(ptr,launch)==1{s.Close()}
}
