import subprocess
from gi.repository import GObject, Nautilus


class FtoSendExtension(GObject.GObject, Nautilus.MenuProvider):
    def _send(self, _menu, files):
        paths = []
        for f in files:
            loc = f.get_location()
            if loc is not None and loc.get_path():
                paths.append(loc.get_path())
        if paths:
            subprocess.Popen(["/usr/bin/fto-ui", "--send", *paths])

    def get_file_items(self, *args):
        files = args[-1]
        if not files:
            return []
        item = Nautilus.MenuItem(
            name="FtoSendExtension::SendWithFTO",
            label="Send with FTO",
            tip="Send selected items using FTO",
            icon="fto-ui",
        )
        item.connect("activate", self._send, files)
        return [item]
