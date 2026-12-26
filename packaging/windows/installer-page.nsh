; Prepended before MUI_PAGE_DIRECTORY by tools/nsiswrap, so the install-scope
; page is an ordinary wizard page: choose the scope, then the destination.
; CatdbScopePage and CatdbScopePageLeave live in installer.nsh.

!include "nsDialogs.nsh"
!define CATDB_SCOPE_PAGE
Page custom CatdbScopePage CatdbScopePageLeave
