/* The obor app. macos/obor.app/Contents/Resources/obor.icns is made from macos/icon.svg (no build step;
   the .icns is committed) with headless Chrome, whose transparent background keeps the corners outside the
   tile transparent, and iconutil, from the repo root:
     chrome="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
     tmp=$(mktemp -d); set=$tmp/obor.iconset; mkdir -p "$set"
     for s in 128 256 512 1024; do
       printf '<!doctype html><style>html,body{margin:0;background:transparent}img{display:block}</style><img src="file://%s/macos/icon.svg" width="%s" height="%s">' "$PWD" "$s" "$s" > "$tmp/wrap.html"
       case $s in 128) n=icon_128x128.png;; 256) n=icon_256x256.png;; 512) n=icon_512x512.png;; 1024) n=icon_512x512@2x.png;; esac
       "$chrome" --headless=new --disable-gpu --hide-scrollbars --default-background-color=00000000 --window-size=$s,$s --screenshot="$set/$n" "file://$tmp/wrap.html"
     done
     iconutil -c icns "$set" -o macos/obor.app/Contents/Resources/obor.icns
   Only the 128, 256, 512 and 1024 px images go in (no 16 or 32: macOS shrinks those onto a grey tile). */
#include <stddef.h>
#include <unistd.h>

/* obor web's default listen: web.DefaultListen in internal/web/web.go, the launchd obor.web agent's address. */
#define OBOR_WEB_URL "http://127.0.0.1:6267/"

int main(void) {
    execl("/usr/bin/open", "open", OBOR_WEB_URL, (char *)NULL);
    return 1;
}
