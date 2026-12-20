Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma
SetCompressorDictSize 64

!ifndef VERSION
  !define VERSION "261220.13"
!endif
!ifndef ROOT
  !define ROOT "..\.."
!endif
!ifndef STAGE
  !define STAGE "..\..\build\windows-amd64"
!endif
!ifndef PAYLOAD
  !define PAYLOAD "..\..\build\installer-payload"
!endif
!ifndef OUTFILE
  !define OUTFILE "..\..\dist\Sookit-Setup-${VERSION}.exe"
!endif
!ifndef ICON
  !define ICON "${STAGE}\sookit.ico"
!endif

!include "MUI2.nsh"
!include "nsDialogs.nsh"
!include "LogicLib.nsh"
!include "Sections.nsh"

Name "Sookit ${VERSION}"
OutFile "${OUTFILE}"
InstallDir "$PROGRAMFILES64\Sookit"
InstallDirRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "InstallLocation"
RequestExecutionLevel admin
ShowInstDetails nevershow
ShowUninstDetails nevershow
Icon "${ICON}"

!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "欢迎安装 Sookit"
!define MUI_WELCOMEPAGE_TEXT "Sookit 是纯 Go 编写的音视频工具箱。安装到 Program Files 时，只有下载更新所需的提权更新器会请求管理员权限，日常使用的主界面以普通权限运行。"
!define MUI_FINISHPAGE_NOAUTOCLOSE
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "${ROOT}\LICENSE"
Page custom ComponentsPage ComponentsPageLeave
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE ValidateInstallDir
!insertmacro MUI_PAGE_DIRECTORY
!define MUI_PAGE_CUSTOMFUNCTION_PRE PreInstall
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
UninstPage custom un.DataPage un.DataPageLeave
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "SimpChinese"

Var gCompDialog
Var gCompFull
Var gCompCompact
Var gCompCustom
Var gCompFFBox
Var gCompYTBox
Var gCompDesktopBox
Var gCompStartBox
Var gCompPreset
Var gCompFFmpeg
Var gCompYTDLP
Var gCompDesktop
Var gCompStartMenu
Var gUnDataDialog
Var gUnAppDataBox
Var gUnLocalDataBox
Var gUnDeleteAppData
Var gUnDeleteLocalData

; Section indexes follow the order of the Section declarations below.
!define SEC_FFMPEG_INDEX 1
!define SEC_YTDLP_INDEX 2
!define SEC_DESKTOP_INDEX 3
!define SEC_STARTMENU_INDEX 4

Function ComponentsPage
  nsDialogs::Create 1018
  Pop $gCompDialog
  ${If} $gCompDialog == error
    Abort
  ${EndIf}
  ${NSD_CreateLabel} 0 0 100% 20u "选择要安装的组件。Sookit 核心程序和卸载程序始终安装；可选组件二进制放在安装目录的 tools 下。"
  Pop $0
  ${NSD_CreateRadioButton} 0 26u 100% 14u "完整安装：核心 + FFmpeg/ffprobe + yt-dlp/Deno"
  Pop $gCompFull
  ${NSD_CreateRadioButton} 0 44u 100% 14u "精简安装：仅核心程序"
  Pop $gCompCompact
  ${NSD_CreateRadioButton} 0 62u 100% 14u "自定义安装：自行选择可选组件"
  Pop $gCompCustom
  ${NSD_OnClick} $gCompFull OnCompFull
  ${NSD_OnClick} $gCompCompact OnCompCompact
  ${NSD_OnClick} $gCompCustom OnCompCustom
  ${NSD_CreateCheckbox} 14u 88u 100% 14u "FFmpeg + ffprobe（安装到 tools\ffmpeg）"
  Pop $gCompFFBox
  ${NSD_CreateCheckbox} 14u 106u 100% 14u "yt-dlp + Deno（安装到 tools\yt-dlp）"
  Pop $gCompYTBox
  ${NSD_OnClick} $gCompFFBox OnCompChecks
  ${NSD_OnClick} $gCompYTBox OnCompChecks
  ${NSD_CreateCheckbox} 14u 124u 100% 14u "添加开始菜单快捷方式"
  Pop $gCompStartBox
  ${NSD_CreateCheckbox} 14u 142u 100% 14u "创建桌面快捷方式"
  Pop $gCompDesktopBox
  ${NSD_CreateLabel} 0 166u 100% 34u "升级安装：已存在的 FFmpeg 或 yt-dlp 组件不会被安装器覆盖，避免把设置页更新过的组件降级；需要更新组件时请在 Sookit 设置 → 依赖更新中操作。"
  Pop $0

  ${If} $gCompPreset == 0
    ${NSD_SetState} $gCompFull ${BST_CHECKED}
    ${NSD_SetState} $gCompFFBox ${BST_CHECKED}
    ${NSD_SetState} $gCompYTBox ${BST_CHECKED}
  ${ElseIf} $gCompPreset == 1
    ${NSD_SetState} $gCompCompact ${BST_CHECKED}
    ${NSD_SetState} $gCompFFBox ${BST_UNCHECKED}
    ${NSD_SetState} $gCompYTBox ${BST_UNCHECKED}
  ${Else}
    ${NSD_SetState} $gCompCustom ${BST_CHECKED}
    ${If} $gCompFFmpeg == 1
      ${NSD_SetState} $gCompFFBox ${BST_CHECKED}
    ${Else}
      ${NSD_SetState} $gCompFFBox ${BST_UNCHECKED}
    ${EndIf}
    ${If} $gCompYTDLP == 1
      ${NSD_SetState} $gCompYTBox ${BST_CHECKED}
    ${Else}
      ${NSD_SetState} $gCompYTBox ${BST_UNCHECKED}
    ${EndIf}
  ${EndIf}
  ${If} $gCompStartMenu == 1
    ${NSD_SetState} $gCompStartBox ${BST_CHECKED}
  ${Else}
    ${NSD_SetState} $gCompStartBox ${BST_UNCHECKED}
  ${EndIf}
  ${If} $gCompDesktop == 1
    ${NSD_SetState} $gCompDesktopBox ${BST_CHECKED}
  ${Else}
    ${NSD_SetState} $gCompDesktopBox ${BST_UNCHECKED}
  ${EndIf}
  nsDialogs::Show
FunctionEnd

Function OnCompFull
  StrCpy $gCompPreset 0
  ${NSD_SetState} $gCompFFBox ${BST_CHECKED}
  ${NSD_SetState} $gCompYTBox ${BST_CHECKED}
FunctionEnd

Function OnCompCompact
  StrCpy $gCompPreset 1
  ${NSD_SetState} $gCompFFBox ${BST_UNCHECKED}
  ${NSD_SetState} $gCompYTBox ${BST_UNCHECKED}
FunctionEnd

Function OnCompCustom
  StrCpy $gCompPreset 2
FunctionEnd

Function OnCompChecks
  StrCpy $gCompPreset 2
  ${NSD_SetState} $gCompFull ${BST_UNCHECKED}
  ${NSD_SetState} $gCompCompact ${BST_UNCHECKED}
  ${NSD_SetState} $gCompCustom ${BST_CHECKED}
FunctionEnd

Function ComponentsPageLeave
  ${NSD_GetState} $gCompFFBox $gCompFFmpeg
  ${NSD_GetState} $gCompYTBox $gCompYTDLP
  ${NSD_GetState} $gCompDesktopBox $gCompDesktop
  ${NSD_GetState} $gCompStartBox $gCompStartMenu
  ${If} $gCompFFmpeg == ${BST_CHECKED}
    SectionSetFlags ${SEC_FFMPEG_INDEX} ${SF_SELECTED}
  ${Else}
    SectionSetFlags ${SEC_FFMPEG_INDEX} 0
  ${EndIf}
  ${If} $gCompYTDLP == ${BST_CHECKED}
    SectionSetFlags ${SEC_YTDLP_INDEX} ${SF_SELECTED}
  ${Else}
    SectionSetFlags ${SEC_YTDLP_INDEX} 0
  ${EndIf}
  ${If} $gCompDesktop == ${BST_CHECKED}
    SectionSetFlags ${SEC_DESKTOP_INDEX} ${SF_SELECTED}
  ${Else}
    SectionSetFlags ${SEC_DESKTOP_INDEX} 0
  ${EndIf}
  ${If} $gCompStartMenu == ${BST_CHECKED}
    SectionSetFlags ${SEC_STARTMENU_INDEX} ${SF_SELECTED}
  ${Else}
    SectionSetFlags ${SEC_STARTMENU_INDEX} 0
  ${EndIf}
FunctionEnd

Function NormalizeInstallDir
  StrCpy $R0 $INSTDIR 1 -1
  ${If} $R0 == "\"
    StrCpy $INSTDIR $INSTDIR -1
  ${EndIf}
  StrCpy $R0 $INSTDIR 6 -6
  ${If} $R0 != "Sookit"
    StrCpy $INSTDIR "$INSTDIR\Sookit"
  ${EndIf}
FunctionEnd

Function ValidateInstallDir
  Call NormalizeInstallDir
FunctionEnd

Function .onInit
  StrCpy $gCompPreset 0
  StrCpy $gCompFFmpeg 1
  StrCpy $gCompYTDLP 1
  StrCpy $gCompDesktop 0
  StrCpy $gCompStartMenu 1
  Call NormalizeInstallDir
  IfSilent init_skip_migration
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "InstallLocation"
  ${If} $0 != ""
    MessageBox MB_OKCANCEL|MB_ICONINFORMATION "检测到旧的当前用户安装（$0）。本安装器不会自动卸载或删除旧版数据；请先卸载旧版 Sookit，再继续安装到 Program Files。点击确定继续，点击取消退出安装。" IDOK init_skip_migration
    Abort
  ${EndIf}
init_skip_migration:
  SectionSetFlags ${SEC_FFMPEG_INDEX} ${SF_SELECTED}
  SectionSetFlags ${SEC_YTDLP_INDEX} ${SF_SELECTED}
  SectionSetFlags ${SEC_DESKTOP_INDEX} 0
  SectionSetFlags ${SEC_STARTMENU_INDEX} ${SF_SELECTED}
FunctionEnd

Function PreInstall
  IfSilent preinstall_kill
  MessageBox MB_OKCANCEL|MB_ICONEXCLAMATION "安装前将关闭正在运行的 Sookit，避免文件被占用。是否继续？" IDOK preinstall_kill
  Abort
preinstall_kill:
  nsExec::ExecToStack 'taskkill.exe /F /IM Sookit.exe'
  Pop $0
  Pop $1
FunctionEnd

Section "Sookit 核心程序（必需）" SecCore
  SectionIn RO
  SetShellVarContext current
  SetOutPath "$INSTDIR"
  File /r "${STAGE}\*"
  File "${STAGE}\.mygo-files"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "DisplayName" "Sookit"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "Publisher" "Sookit"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "DisplayIcon" "$INSTDIR\Sookit.exe"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "NoModify" 1
  WriteRegDWORD HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "NoRepair" 1
SectionEnd

Section "FFmpeg + ffprobe" SecFFmpeg
  SetOutPath "$INSTDIR\tools\ffmpeg"
  ${IfNot} ${FileExists} "$INSTDIR\tools\ffmpeg\ffmpeg.exe"
    File "${PAYLOAD}\ffmpeg\ffmpeg.exe"
    File "${PAYLOAD}\ffmpeg\ffprobe.exe"
  ${EndIf}
SectionEnd

Section "yt-dlp + Deno" SecYTDLP
  SetOutPath "$INSTDIR\tools\yt-dlp"
  ${IfNot} ${FileExists} "$INSTDIR\tools\yt-dlp\yt-dlp.exe"
    File "${PAYLOAD}\yt-dlp\yt-dlp.exe"
    File "${PAYLOAD}\yt-dlp\deno.exe"
  ${EndIf}
SectionEnd

Section /o "桌面快捷方式" SecDesktop
  SetShellVarContext current
  CreateShortcut "$DESKTOP\Sookit.lnk" "$INSTDIR\Sookit.exe" "" "$INSTDIR\Sookit.exe" 0
SectionEnd

Section "开始菜单快捷方式" SecStartMenu
  SetShellVarContext current
  CreateDirectory "$SMPROGRAMS\Sookit"
  CreateShortcut "$SMPROGRAMS\Sookit\Sookit.lnk" "$INSTDIR\Sookit.exe" "" "$INSTDIR\Sookit.exe" 0
  CreateShortcut "$SMPROGRAMS\Sookit\卸载 Sookit.lnk" "$INSTDIR\Uninstall.exe"
SectionEnd

Function un.DataPage
  nsDialogs::Create 1018
  Pop $gUnDataDialog
  ${If} $gUnDataDialog == error
    Abort
  ${EndIf}
  ${NSD_CreateLabel} 0 0 100% 32u "卸载将移除 Sookit 程序和安装目录。以下个人数据默认保留，只有勾选才会删除："
  Pop $0
  ${NSD_CreateCheckbox} 0 38u 100% 16u "同时删除应用数据：$APPDATA\Sookit（配置、任务记录、工作区记录、更新状态）"
  Pop $gUnAppDataBox
  ${NSD_CreateCheckbox} 0 58u 100% 16u "同时删除本机缓存数据：$LOCALAPPDATA\Sookit（封面、日志、缓存）"
  Pop $gUnLocalDataBox
  ${If} $gUnDeleteAppData == 1
    ${NSD_SetState} $gUnAppDataBox ${BST_CHECKED}
  ${Else}
    ${NSD_SetState} $gUnAppDataBox ${BST_UNCHECKED}
  ${EndIf}
  ${If} $gUnDeleteLocalData == 1
    ${NSD_SetState} $gUnLocalDataBox ${BST_CHECKED}
  ${Else}
    ${NSD_SetState} $gUnLocalDataBox ${BST_UNCHECKED}
  ${EndIf}
  nsDialogs::Show
FunctionEnd

Function un.DataPageLeave
  ${NSD_GetState} $gUnAppDataBox $gUnDeleteAppData
  ${NSD_GetState} $gUnLocalDataBox $gUnDeleteLocalData
FunctionEnd

Function un.onInit
  StrCpy $gUnDeleteAppData 0
  StrCpy $gUnDeleteLocalData 0
  IfSilent un_no_prompt
  MessageBox MB_OKCANCEL|MB_ICONEXCLAMATION "卸载前将关闭正在运行的 Sookit，避免文件被占用。是否继续？" IDOK un_no_prompt
  Abort
un_no_prompt:
  nsExec::ExecToStack 'taskkill.exe /F /IM Sookit.exe'
  Pop $0
  Pop $1
FunctionEnd

Section "Uninstall"
  SetShellVarContext current
  Delete "$DESKTOP\Sookit.lnk"
  Delete "$SMPROGRAMS\Sookit\Sookit.lnk"
  Delete "$SMPROGRAMS\Sookit\卸载 Sookit.lnk"
  RMDir "$SMPROGRAMS\Sookit"
  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop"
  RMDir /r "$INSTDIR"
  ${If} $gUnDeleteAppData == 1
    RMDir /r "$APPDATA\Sookit"
  ${EndIf}
  ${If} $gUnDeleteLocalData == 1
    RMDir /r "$LOCALAPPDATA\Sookit"
  ${EndIf}
SectionEnd
