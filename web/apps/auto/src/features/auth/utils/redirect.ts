// safeRedirect returns where to go after logging in. Only paths on this site are
// allowed: an absolute URL or a protocol-relative "//evil.example" in
// ?redirectTo= would turn the login page into an open redirect.
export function safeRedirect(redirectTo: string | null, fallback = '/'): string {
  if (!redirectTo || !redirectTo.startsWith('/') || redirectTo.startsWith('//') || redirectTo.startsWith('/\\')) {
    return fallback
  }
  return redirectTo
}
