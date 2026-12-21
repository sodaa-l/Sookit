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

!define INNO_UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\{F3A8B7C2-5E4D-4A2B-9C1E-8B7D6A5F4E3D}_is1"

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
!define MUI_PAGE_CUSTOMFUNCTION_PRE DirectoryPagePre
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
Var gInnoMigration
Var gInnoPath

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
  ${NSD_CreateLabel} 0 0 100% 20u "Sookit 核心程序与 aria2c 始终安装；可选组件位于安装目录的 tools 下。"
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
  ${NSD_CreateLabel} 0 166u 100% 34u "升级安装不会覆盖已有的 FFmpeg 或 yt-dlp；aria2c 随核心程序更新。yt-dlp/Deno 可在 Sookit 设置 → 依赖更新中更新。"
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

Function DirectoryPagePre
  ; An existing Inno install is migrated in place (its path came from the old
  ; uninstall entry); hiding the directory page prevents choosing another path
  ; while the old directory would still need cleanup.
  ${If} $gInnoMigration == 1
    Abort
  ${EndIf}
FunctionEnd

Function DetectInnoInstall
  StrCpy $gInnoMigration 0
  StrCpy $gInnoPath ""
  ; Old PyQt6 installer is Inno Setup, installed per-machine with
  ; ArchitecturesInstallIn64BitMode. SetRegView 64 is set in .onInit.
  ReadRegStr $R2 HKLM "${INNO_UNINSTALL_KEY}" "InstallLocation"
  ${If} $R2 == ""
    ReadRegStr $R2 HKLM "${INNO_UNINSTALL_KEY}" "Inno Setup: App Path"
  ${EndIf}
  ${If} $R2 == ""
    ReadRegStr $R2 HKCU "${INNO_UNINSTALL_KEY}" "InstallLocation"
  ${EndIf}
  ${If} $R2 == ""
    ReadRegStr $R2 HKCU "${INNO_UNINSTALL_KEY}" "Inno Setup: App Path"
  ${EndIf}
  ${If} $R2 == ""
    Return
  ${EndIf}
  ; Strip a trailing backslash so $INSTDIR matches the old path exactly.
  StrCpy $R3 $R2 1 -1
  ${If} $R3 == "\"
    StrCpy $R2 $R2 -1
  ${EndIf}
  StrCpy $gInnoPath $R2
  StrCpy $gInnoMigration 1
FunctionEnd

; Migrates an old PyQt6/Inno Setup installation in place:
;  - keeps the old tools directory (user-updated yt-dlp/Deno, FFmpeg, aria2c),
;  - keeps %APPDATA%\Sookit and %LOCALAPPDATA%\Sookit untouched,
;  - removes old program files, old shortcuts, old Inno uninstaller/key.
; We never execute the old uninstaller: its UninstallDelete removes both user
; data directories by default.
Function MigrateFromOldInno
  ${If} $gInnoMigration != 1
    Return
  ${EndIf}
  StrCpy $R4 0
  ${If} ${FileExists} "$INSTDIR\tools\*"
    RMDir /r "$INSTDIR.migrating-tools"
    ClearErrors
    Rename "$INSTDIR\tools" "$INSTDIR.migrating-tools"
    IfErrors mig_tools_save_failed
    StrCpy $R4 1
  ${EndIf}
  Delete "$DESKTOP\Sookit.lnk"
  Delete "$SMPROGRAMS\Sookit\Sookit.lnk"
  Delete "$SMPROGRAMS\Sookit\卸载 Sookit.lnk"
  RMDir "$SMPROGRAMS\Sookit"
  RMDir /r "$INSTDIR"
  CreateDirectory "$INSTDIR"
  ${If} $R4 == 1
    ClearErrors
    Rename "$INSTDIR.migrating-tools" "$INSTDIR\tools"
    IfErrors mig_tools_restore_failed
  ${EndIf}
  DeleteRegKey HKLM "${INNO_UNINSTALL_KEY}"
  DeleteRegKey HKCU "${INNO_UNINSTALL_KEY}"
  Return

mig_tools_save_failed:
  MessageBox MB_ICONSTOP|MB_OK "无法保留旧版 tools 目录（文件可能被占用）：$INSTDIR\tools。安装已停止，未删除文件。请关闭占用该目录的程序后重试。"
  Abort

mig_tools_restore_failed:
  MessageBox MB_ICONSTOP|MB_OK "已将旧版 tools 暂存到 $INSTDIR.migrating-tools，但恢复失败。请先不要删除该目录；关闭占用文件后重新运行安装器，或手动移回 tools 后再试。"
  Abort
FunctionEnd

Function .onInit
  SetRegView 64
  StrCpy $gCompPreset 0
  StrCpy $gCompFFmpeg 1
  StrCpy $gCompYTDLP 1
  StrCpy $gCompDesktop 0
  StrCpy $gCompStartMenu 1
  Call DetectInnoInstall
  ${If} $gInnoMigration == 1
    ; Upgrade the legacy installer in place; do not honor a different /D here.
    StrCpy $INSTDIR $gInnoPath
    IfSilent init_inno_prompt_done
    MessageBox MB_OKCANCEL|MB_ICONINFORMATION "检测到旧版 PyQt6 Sookit（Inno Setup 安装）：$gInnoPath。继续安装将沿用该目录：保留其中 tools 子目录（已有的 FFmpeg、yt-dlp、Deno、aria2c 等）以及 %APPDATA%\Sookit 和 %LOCALAPPDATA%\Sookit 的用户数据；替换其余程序文件并移除旧 Inno 卸载器和旧卸载登记。不会运行旧卸载器。点击确定继续，点击取消退出安装。" IDOK init_inno_prompt_done
    Abort
init_inno_prompt_done:
  ${Else}
    Call NormalizeInstallDir
  ${EndIf}

  IfSilent init_skip_mygo_peruser
  ReadRegStr $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop" "InstallLocation"
  ${If} $0 != ""
    MessageBox MB_OKCANCEL|MB_ICONINFORMATION "检测到旧的当前用户安装（$0）。本安装器不会自动卸载或删除旧版数据；请先卸载旧版 Sookit，再继续安装到 Program Files。点击确定继续，点击取消退出安装。" IDOK init_skip_mygo_peruser
    Abort
  ${EndIf}
init_skip_mygo_peruser:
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
  Call MigrateFromOldInno
  SetOutPath "$INSTDIR"
  File /r "${STAGE}\*"
  File "${STAGE}\.mygo-files"
  SetOutPath "$INSTDIR\tools\aria2c"
  File "${PAYLOAD}\aria2c\aria2c.exe"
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
  SetRegView 64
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
