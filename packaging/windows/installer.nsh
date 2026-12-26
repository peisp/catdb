; MyGo's Windows installer is a per-user install: %LOCALAPPDATA%, HKCU,
; RequestExecutionLevel user. These hooks add a normal install-scope page
; (All users / Only the current user) without changing the per-user default.
;
;   * The scope page appears before the destination page. Choosing all users
;     installs to Program Files, adds an all-users Start menu shortcut and
;     writes the uninstall entry under HKLM; choosing the current user keeps
;     the per-user install this installer has always made.
;   * /ALLUSERS and /CURRENTUSER choose the scope without the page. A silent
;     install without either flag keeps installing for the current user, as
;     install.ps1 expects.
;   * Choosing all users needs administrator rights. Because the generated
;     installer is asInvoker, it restarts itself elevated with ExecShell runas
;     when it is not elevated yet. The uninstaller does the same.
;
; MyGo's installerInclude is included after its pages, so the page command
; itself comes from packaging/windows/installer-page.nsh, which scripts/
; build-windows.sh prepends before MUI_PAGE_DIRECTORY through a small
; makensis wrapper. A direct `go tool mygo build` without the wrapper still
; works: without CATDB_SCOPE_PAGE the init code falls back to a Yes/No prompt.

!include "LogicLib.nsh"
!include "StrFunc.nsh"
!include "nsDialogs.nsh"
${Using:StrFunc} StrStr

!define CATDB_UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\com.catdb.app"
!define CATDB_INSTALL_DIR "catdb"
!define CATDB_ALL_USERS_FLAG "/ALLUSERS"
!define CATDB_CURRENT_USER_FLAG "/CURRENTUSER"
!define CATDB_ELEVATED_FLAG "/CATDB_ELEVATED"

Var CatdbParams
Var CatdbAllArg
Var CatdbCurrentArg
Var CatdbElevatedArg
Var CatdbAccount
Var CatdbElevated
Var CatdbAllUsers
Var CatdbShowPage
Var CatdbChoice
Var CatdbApplied
Var CatdbPerUserDir
Var CatdbScopeDialog
Var CatdbScopeAllRadio
Var CatdbScopeCurrentRadio

LangString CATDB_SCOPE_TITLE ${LANG_ENGLISH} "Choose install scope"
LangString CATDB_SCOPE_TITLE ${LANG_SIMPCHINESE} "选择安装范围"
LangString CATDB_SCOPE_SUBTITLE ${LANG_ENGLISH} "Who should catdb be installed for?"
LangString CATDB_SCOPE_SUBTITLE ${LANG_SIMPCHINESE} "要为谁安装 catdb？"
LangString CATDB_SCOPE_ALL ${LANG_ENGLISH} "All users"
LangString CATDB_SCOPE_ALL ${LANG_SIMPCHINESE} "所有用户"
LangString CATDB_SCOPE_ALL_DESC ${LANG_ENGLISH} "Installs to %ProgramFiles%\catdb for everyone on this computer. Requires administrator permission."
LangString CATDB_SCOPE_ALL_DESC ${LANG_SIMPCHINESE} "安装到 %ProgramFiles%\catdb，这台电脑上的所有用户都可以使用。需要管理员权限。"
LangString CATDB_SCOPE_CURRENT ${LANG_ENGLISH} "Only the current user"
LangString CATDB_SCOPE_CURRENT ${LANG_SIMPCHINESE} "仅当前用户"
LangString CATDB_SCOPE_CURRENT_DESC ${LANG_ENGLISH} "Installs to %LOCALAPPDATA%\Programs\catdb for you only. Does not require administrator permission."
LangString CATDB_SCOPE_CURRENT_DESC ${LANG_SIMPCHINESE} "仅安装到你的 %LOCALAPPDATA%\Programs\catdb。不需要管理员权限。"
LangString CATDB_INSTALL_SCOPE ${LANG_ENGLISH} "Install catdb for all users of this computer?$\r$\n$\r$\nYes: all users (administrator permission required; installs to Program Files)$\r$\nNo: only the current user (installs to the user's AppData folder)"
LangString CATDB_INSTALL_SCOPE ${LANG_SIMPCHINESE} "是否为这台电脑的所有用户安装 catdb？$\r$\n$\r$\n是：所有用户（需要管理员权限，安装到 Program Files）$\r$\n否：仅当前用户（安装到当前用户的 AppData 目录）"
LangString CATDB_ALL_USERS_ADMIN ${LANG_ENGLISH} "Installing for all users needs administrator permission.$\r$\n$\r$\nRun the installer as an administrator, or choose to install for the current user only."
LangString CATDB_ALL_USERS_ADMIN ${LANG_SIMPCHINESE} "为所有用户安装需要管理员权限。$\r$\n$\r$\n请以管理员身份运行安装程序，或选择仅给当前用户安装。"
LangString CATDB_ELEVATION_FAILED ${LANG_ENGLISH} "Could not start the installer as administrator. The install was cancelled."
LangString CATDB_ELEVATION_FAILED ${LANG_SIMPCHINESE} "无法以管理员身份启动安装程序，安装已取消。"
LangString CATDB_UNINSTALL_ADMIN ${LANG_ENGLISH} "Uninstalling catdb for all users needs administrator permission. Run the uninstaller as an administrator."
LangString CATDB_UNINSTALL_ADMIN ${LANG_SIMPCHINESE} "为所有用户卸载 catdb 需要管理员权限。请以管理员身份运行卸载程序。"

!macro customInit
  Call CatdbInitScope
!macroend

!macro customInstall
  ${If} $CatdbAllUsers == 1
    Call CatdbRegisterAllUsers
  ${EndIf}
!macroend

!macro customUnInstall
  ${If} $CatdbAllUsers == 1
    DeleteRegKey HKLM "${CATDB_UNINSTALL_KEY}"
  ${EndIf}
!macroend

; un.onInit runs before the generated Uninstall section closes the app or
; removes shortcuts, so the scope is known (and elevation obtained) first.
Function un.onInit
  Call un.CatdbPrepareUninstall
FunctionEnd

Function CatdbInitScope
  StrCpy $CatdbAllUsers 0
  StrCpy $CatdbElevated 0
  StrCpy $CatdbShowPage 0
  StrCpy $CatdbChoice 0
  StrCpy $CatdbApplied -1
  StrCpy $CatdbPerUserDir $INSTDIR
  ${GetParameters} $CatdbParams
  ${StrStr} $CatdbAllArg $CatdbParams "${CATDB_ALL_USERS_FLAG}"
  ${StrStr} $CatdbCurrentArg $CatdbParams "${CATDB_CURRENT_USER_FLAG}"
  ${StrStr} $CatdbElevatedArg $CatdbParams "${CATDB_ELEVATED_FLAG}"

  UserInfo::GetAccountType
  Pop $CatdbAccount
  ${If} $CatdbAccount == "Admin"
  ${OrIf} $CatdbAccount == "Power"
    StrCpy $CatdbElevated 1
  ${EndIf}

  ; An explicit /CURRENTUSER is always the per-user path, even inside an
  ; elevated process.
  ${If} $CatdbCurrentArg != ""
    Return
  ${EndIf}

  ${If} $CatdbAllArg != ""
    ${If} $CatdbElevated == 1
      Call CatdbUseAllUsers
    ${Else}
      ; We already restarted elevated once. Do not loop when elevation did
      ; not produce an administrator token.
      ${If} $CatdbElevatedArg != ""
        MessageBox MB_OK|MB_ICONSTOP "$(CATDB_ALL_USERS_ADMIN)"
        SetErrorLevel 1
        Quit
      ${EndIf}
      Call CatdbElevate
      Quit
    ${EndIf}
    Return
  ${EndIf}

  ; Keep the existing silent-install contract (install.ps1 and the app's
  ; updater call the installer with /S): current user unless /ALLUSERS says
  ; otherwise.
  IfSilent CatdbInitDone

  !ifdef CATDB_SCOPE_PAGE
    ; Pre-select the install this user already has; otherwise offer all users.
    ReadRegStr $0 HKCU "${CATDB_UNINSTALL_KEY}" "InstallLocation"
    ${If} $0 != ""
      StrCpy $CatdbChoice 0
    ${Else}
      StrCpy $CatdbChoice 1
    ${EndIf}
    StrCpy $CatdbShowPage 1
    Return
  !else
    ; A direct `go tool mygo build` does not load installer-page.nsh. Keep a
    ; prompt for that path so a plain build still offers both scopes.
    MessageBox MB_YESNOCANCEL|MB_ICONQUESTION "$(CATDB_INSTALL_SCOPE)" IDNO CatdbInitDone IDCANCEL CatdbInitCancel
    ${If} $CatdbElevated == 1
      Call CatdbUseAllUsers
      Return
    ${EndIf}
    Call CatdbElevate
    Quit

  CatdbInitCancel:
    Quit
  !endif

CatdbInitDone:
FunctionEnd

; CatdbScopePage is registered by installer-page.nsh before MUI_PAGE_DIRECTORY.
; It is the normal wizard scope page: All users / Only the current user.
Function CatdbScopePage
  ${If} $CatdbShowPage != 1
    Abort
  ${EndIf}
  nsDialogs::Create 1018
  Pop $CatdbScopeDialog
  ${If} $CatdbScopeDialog == error
    Abort
  ${EndIf}
  !insertmacro MUI_HEADER_TEXT "$(CATDB_SCOPE_TITLE)" "$(CATDB_SCOPE_SUBTITLE)"

  ${NSD_CreateRadioButton} 0 4u 100% 12u "$(CATDB_SCOPE_ALL)"
  Pop $CatdbScopeAllRadio
  ${NSD_CreateLabel} 16u 20u 100% 24u "$(CATDB_SCOPE_ALL_DESC)"
  Pop $0
  ${NSD_CreateRadioButton} 0 53u 100% 12u "$(CATDB_SCOPE_CURRENT)"
  Pop $CatdbScopeCurrentRadio
  ${NSD_CreateLabel} 16u 69u 100% 24u "$(CATDB_SCOPE_CURRENT_DESC)"
  Pop $0

  ${If} $CatdbChoice == 1
    ${NSD_Check} $CatdbScopeAllRadio
  ${Else}
    ${NSD_Check} $CatdbScopeCurrentRadio
  ${EndIf}
  nsDialogs::Show
FunctionEnd

Function CatdbScopePageLeave
  StrCpy $0 0
  ${NSD_GetState} $CatdbScopeAllRadio $0
  ${If} $0 == ${BST_CHECKED}
    StrCpy $1 1
  ${Else}
    StrCpy $1 0
  ${EndIf}
  StrCpy $CatdbChoice $1

  ; Back from the directory page without changing scope keeps a path the
  ; user chose there.
  ${If} $CatdbApplied == $1
    Return
  ${EndIf}

  ${If} $1 == 1
    ${If} $CatdbElevated == 1
      Call CatdbUseAllUsers
      StrCpy $CatdbApplied 1
    ${Else}
      Call CatdbElevate
      Quit
    ${EndIf}
  ${Else}
    StrCpy $CatdbAllUsers 0
    SetShellVarContext current
    StrCpy $INSTDIR $CatdbPerUserDir
    StrCpy $CatdbApplied 0
  ${EndIf}
FunctionEnd

Function CatdbElevate
  StrCpy $0 "${CATDB_ELEVATED_FLAG} ${CATDB_ALL_USERS_FLAG}"
  ${If} ${Silent}
    StrCpy $0 "$0 /S"
  ${EndIf}
  ; NSIS's /D= must stay the last argument. $INSTDIR already holds a /D=
  ; from this command line when one was given.
  ${StrStr} $1 $CatdbParams "/D="
  ${If} $1 != ""
    StrCpy $0 "$0 /D=$INSTDIR"
  ${EndIf}
  ClearErrors
  ExecShell "runas" "$EXEPATH" "$0"
  ${If} ${Errors}
    MessageBox MB_OK|MB_ICONSTOP "$(CATDB_ELEVATION_FAILED)"
    SetErrorLevel 1
  ${EndIf}
FunctionEnd

Function CatdbUseAllUsers
  StrCpy $CatdbAllUsers 1
  SetShellVarContext all

  ; A custom /D= from this command line wins, as it does in the per-user
  ; install. Otherwise reuse the existing all-users folder, if there is one,
  ; and finally fall back to Program Files.
  ${StrStr} $0 $CatdbParams "/D="
  ${If} $0 == ""
    ReadRegStr $0 HKLM "${CATDB_UNINSTALL_KEY}" "InstallLocation"
    ${If} $0 == ""
      StrCpy $0 "$PROGRAMFILES64\${CATDB_INSTALL_DIR}"
    ${EndIf}
    StrCpy $INSTDIR $0
  ${EndIf}
FunctionEnd

; MyGo writes the Add/Remove Programs entry and its values under HKCU even
; when this hook moves the files to Program Files. Move that entry to HKLM
; for an all-users install and leave no per-user copy behind.
!macro CatdbMoveUninstallString NAME
  ReadRegStr $1 HKCU "${CATDB_UNINSTALL_KEY}" "${NAME}"
  ${If} $1 != ""
    WriteRegStr HKLM "${CATDB_UNINSTALL_KEY}" "${NAME}" "$1"
  ${EndIf}
!macroend

Function CatdbRegisterAllUsers
  !insertmacro CatdbMoveUninstallString "DisplayName"
  !insertmacro CatdbMoveUninstallString "DisplayVersion"
  !insertmacro CatdbMoveUninstallString "DisplayIcon"
  !insertmacro CatdbMoveUninstallString "Publisher"
  !insertmacro CatdbMoveUninstallString "InstallLocation"
  !insertmacro CatdbMoveUninstallString "UninstallString"
  !insertmacro CatdbMoveUninstallString "QuietUninstallString"
  WriteRegDWORD HKLM "${CATDB_UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${CATDB_UNINSTALL_KEY}" "NoRepair" 1
  DeleteRegKey HKCU "${CATDB_UNINSTALL_KEY}"
FunctionEnd

Function un.CatdbPrepareUninstall
  StrCpy $CatdbAllUsers 0
  ReadRegStr $0 HKLM "${CATDB_UNINSTALL_KEY}" "InstallLocation"
  ${If} $0 == ""
    Return
  ${EndIf}
  ${If} $0 != $INSTDIR
    Return
  ${EndIf}
  StrCpy $CatdbAllUsers 1

  ; The generated uninstaller inherits asInvoker. An all-users uninstall
  ; deletes files in Program Files and the HKLM entry, so restart it elevated
  ; before the generated Uninstall section starts (this runs in un.onInit).
  UserInfo::GetAccountType
  Pop $0
  ${If} $0 == "Admin"
  ${OrIf} $0 == "Power"
    SetShellVarContext all
    Return
  ${EndIf}

  StrCpy $1 ""
  ${If} ${Silent}
    StrCpy $1 "/S"
  ${EndIf}
  ClearErrors
  ExecShell "runas" "$INSTDIR\Uninstall.exe" "$1"
  ${If} ${Errors}
    MessageBox MB_OK|MB_ICONSTOP "$(CATDB_UNINSTALL_ADMIN)"
    SetErrorLevel 1
  ${EndIf}
  Quit
FunctionEnd
