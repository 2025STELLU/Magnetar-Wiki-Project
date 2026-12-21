"""Local Chromium capture, with no injected UI or external recording service."""
from contextlib import contextmanager
import json
from pathlib import Path
import time


class Recording:
    def __init__(self, pages, output):
        self.pages = pages
        self.output = output
        self.scenes = []

    @contextmanager
    def scene(self, slug, views, title, detail):
        if self.output is None:
            yield
            return
        root = self.output / slug
        root.mkdir(parents=True, exist_ok=True)
        started = time.monotonic()
        frames, streams, last_frames = {}, {}, {}

        def capture(label, data):
            instant = max(0.0, time.monotonic() - started)
            if last_frames.get(label) == data:
                return
            seq = frames[label]
            name = f"{label}-{len(seq):05d}.jpg"
            (root / name).write_bytes(data)
            seq.append([instant if seq else 0.0, name])
            last_frames[label] = data

        try:
            for label in views:
                p = self.pages[label]
                frames[label] = []
                capture(label, p.screenshot(type="jpeg", quality=90))
                streams[label] = p.screencast
                streams[label].start(on_frame=lambda f, k=label: capture(k, f['data']), size=p.viewport_size, quality=91)
            yield
        finally:
            for label in streams:
                streams[label].stop()
            duration = time.monotonic() - started
            entry = {"slug":slug, "views":list(views), "title":title, "detail":detail,
                     "duration":round(duration,3), "frames":frames}
            self.scenes.append(entry)
            (self.output / "takes.json").write_text(json.dumps(self.scenes, ensure_ascii=False, indent=1))
