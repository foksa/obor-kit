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
#include <pwd.h>
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>

/* Where a click leads when obor is not installed any more and the app still is. */
#define OBOR_INSTALL_URL "https://github.com/foksa/obor-kit#install"

/* A click is `obor web open --alert`: obor starts its page when it does not run, opens it, and shows an alert when it
   cannot. This returns only when there is no home or no obor there to start. */
static void open_web(void) {
    const char *home = getenv("HOME");
    char *obor, *kit, *shim;

    if (home == NULL || *home == '\0') {
        struct passwd *pw = getpwuid(getuid());
        if (pw == NULL || pw->pw_dir == NULL || setenv("HOME", pw->pw_dir, 1) != 0) return;
        home = pw->pw_dir;
    }
    if (asprintf(&obor, "%s/.obor/bin/obor", home) < 0) return;
    if (asprintf(&kit, "%s/.obor/kit", home) < 0) return;
    if (asprintf(&shim, "%s/bin/obor", kit) < 0) return;
    /* obor from replaces itself with the kit's shim: without one it could only fail, with no alert. */
    if (access(shim, X_OK) != 0) return;
    execl(obor, obor, "from", kit, "web", "open", "--alert", (char *)NULL);
}

int main(void) {
    open_web();
    execl("/usr/bin/open", "open", OBOR_INSTALL_URL, (char *)NULL);
    return 1;
}
