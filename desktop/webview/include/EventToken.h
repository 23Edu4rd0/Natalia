// Cabeçalho do SDK do Windows que o mingw-w64 não traz (usado pelo WebView2.h).
#ifndef __eventtoken_h__
#define __eventtoken_h__
#ifdef __cplusplus
extern "C" {
#endif
typedef struct EventRegistrationToken { __int64 value; } EventRegistrationToken;
#ifdef __cplusplus
}
#endif
#endif
