import { NextResponse } from "next/server";
import type { NextRequest } from "next/server";

export function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;
  if (pathname === "/login") return NextResponse.next();
  if (request.cookies.has("mega_session")) return NextResponse.next();
  return NextResponse.redirect(new URL("/login", request.url));
}

export const config = {
  matcher: [
    "/((?!api/|_next/|art/|fonts/|icons/|favicon.ico|icon.png|apple-icon.png|manifest.webmanifest|dl-sw.js).*)",
  ],
};
