#!/usr/bin/env python3
"""Makes the pictures and the videos that show topdf. Needs Go, LibreOffice,
poppler-utils, ffmpeg, Pillow and the Inter and JetBrains Mono fonts. All text is made up here.

    python3 -B make.py OUT      # writes old-fonts.png and demo.gif into docs/samples,
                                # demo-{en,vi}.mp4 (wide), demo-{en,vi}-tall.mp4
                                # and cover-{en,vi}.png into OUT
"""

import functools
import multiprocessing
import os
import pathlib
import subprocess
import sys
import tempfile
import time
from xml.sax.saxutils import escape

from PIL import Image, ImageChops, ImageDraw, ImageFilter, ImageFont

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parent.parent
SAMPLES = ROOT / "docs" / "samples"
FPS = 30
BG, PANEL, INK, DIM, GREEN, AMBER = "#0f1720", "#1b2634", "#e8eef5", "#8a9bb0", "#7ee0a1", "#ffcc66"

# What the old Vietnamese fonts have from byte 0xA1 on, as the engine reads it.
TCVN3 = "ĂÂÊÔƠƯĐăâêôơưđ......àảãáạ.ằẳẵắ.......ặầẩẫấậè.ẻẽéẹềểễếệìỉ...ĩíịò.ỏõóọồổỗốộờởỡớợù.ủũúụừửữứựỳỷỹýỵ"
CODES = {c: chr(0xA1 + i) for i, c in enumerate(TCVN3) if c != "."}

LETTER = [
    ("H", "CỘNG HÒA XÃ HỘI CHỦ NGHĨA VIỆT NAM"),
    ("h", "Độc lập - Tự do - Hạnh phúc"),
    ("H", "ĐƠN XIN NGHỈ PHÉP"),
    ("", "Kính gửi: Trưởng phòng Hành chính."),
    ("", "Tôi tên là Nguyễn Thị Ngọc Ánh, hiện đang làm việc tại phòng Kế toán."),
    ("", "Nay tôi làm đơn này xin được nghỉ phép ba ngày để giải quyết việc gia đình."),
    ("", "Trong thời gian nghỉ, công việc của tôi được bàn giao cho đồng nghiệp."),
    ("", "Rất mong được lãnh đạo xem xét và đồng ý. Tôi xin chân thành cảm ơn."),
]


def old_font(text, capitals):
    """The bytes a typist's .VnTime or .VnTimeH text holds."""
    if capitals:
        text = text.lower()
    return "".join(CODES.get(c, c) for c in text)


def old_doc(folder):
    styles, body = "", ""
    for name, font, size, align in (("H", ".VnTimeH", 15, "center"), ("h", ".VnTime", 14, "center"), ("B", ".VnTime", 14, "justify")):
        styles += (f'<style:style style:name="{name}" style:family="paragraph">'
                   f'<style:paragraph-properties fo:text-align="{align}" fo:margin-bottom="0.3cm"/>'
                   f'<style:text-properties style:font-name="{name}" fo:font-size="{size}pt"/></style:style>')
    fonts = "".join(f'<style:font-face style:name="{n}" svg:font-family="\'{f}\'"/>' for n, f in (("H", ".VnTimeH"), ("h", ".VnTime"), ("B", ".VnTime")))
    for kind, text in LETTER:
        body += f'<text:p text:style-name="{kind or "B"}">{escape(old_font(text, kind == "H"))}</text:p>'
    ns = " ".join(f'xmlns:{k}="urn:oasis:names:tc:opendocument:xmlns:{v}:1.0"' for k, v in
                  (("office", "office"), ("style", "style"), ("text", "text"), ("fo", "xsl-fo-compatible"), ("svg", "svg-compatible")))
    flat = folder / "don-cu.fodt"
    flat.write_text(f'<?xml version="1.0" encoding="UTF-8"?><office:document {ns} office:version="1.3" office:mimetype="application/vnd.oasis.opendocument.text">'
                    f'<office:font-face-decls>{fonts}</office:font-face-decls><office:automatic-styles>{styles}</office:automatic-styles>'
                    f'<office:body><office:text>{body}</office:text></office:body></office:document>', encoding="utf-8")
    office(folder, flat, "doc")
    return folder / "don-cu.doc"


def office(folder, file, kind):
    subprocess.run(["soffice", f"-env:UserInstallation=file://{folder}/profile", "--headless", "--convert-to", kind, "--outdir", str(folder), str(file)],
                   check=True, capture_output=True)


@functools.cache
def font(size, weight="Regular", mono=False):
    family = "JetBrains Mono" if mono else "Inter Variable"
    path = subprocess.run(["fc-match", "-f", "%{file}", family if mono else f"{family}:style={weight}"], capture_output=True, text=True, check=True).stdout
    face = ImageFont.truetype(path, size)
    try:
        face.set_variation_by_name(weight.encode())  # a variable font has all weights in one file
    except (OSError, ValueError):
        pass
    return face


WORDS = {
    "en": dict(hook="Old file looks like this?", fixed="topdf reads it.", sub="Office files to PDF, without Office",
               notice="Word 97 notice", pay="Excel payroll", deck="PowerPoint slide", kinds="10 formats", kinds2="old .doc .xls .ppt too",
               none="Nothing to install", none2="no Office, no LibreOffice, no server", free="Open source", free2="Go · Apache-2.0",
               end="Try your own files", without="without the old .VnTime font: LibreOffice", cover="Old Vietnamese documents, readable again"),
    "vi": dict(hook="Mở tệp cũ ra thế này?", fixed="topdf đọc được.", sub="Đổi tệp Office sang PDF, không cần Office",
               notice="Thông báo Word 97", pay="Bảng lương Excel", deck="Slide PowerPoint", kinds="10 định dạng", kinds2="cả .doc .xls .ppt đời cũ",
               none="Không phải cài thêm", none2="không Office, không LibreOffice, không máy chủ", free="Mã nguồn mở", free2="Go · Apache-2.0",
               end="Thử bằng tệp của bạn", without="máy không có font cũ .VnTime: LibreOffice", cover="Tệp font cũ, đọc lại được"),
}


def ease(t):
    t = min(max(t, 0), 1)
    return 1 - (1 - t) ** 3


@functools.cache
def backdrop(w, h):
    """A dark ground with two soft lights."""
    small = Image.new("RGB", (w // 8, h // 8), BG)
    d = ImageDraw.Draw(small)
    sw, sh = small.size
    d.ellipse((-sw * 0.3, -sh * 0.4, sw * 0.6, sh * 0.5), fill="#1c3a5c")
    d.ellipse((sw * 0.55, sh * 0.6, sw * 1.3, sh * 1.3), fill="#163d33")
    return small.filter(ImageFilter.GaussianBlur(min(sw, sh) / 6)).resize((w, h), Image.BICUBIC)


def sheet(image, width=None, height=None):
    """A page scaled into the box, with a shadow around it."""
    ratio = min((width or 1e9) / image.width, (height or 1e9) / image.height)
    page_ = image.resize((round(image.width * ratio), round(image.height * ratio)), Image.LANCZOS)
    pad = 60
    out = Image.new("RGBA", (page_.width + 2 * pad, page_.height + 2 * pad))
    ImageDraw.Draw(out).rectangle((pad, pad + 18, pad + page_.width, pad + 18 + page_.height), fill=(0, 0, 0, 170))
    out = out.filter(ImageFilter.GaussianBlur(24))
    out.paste(page_, (pad, pad))
    return out


def put(canvas_, image, x, y, alpha=1.0):
    """Pastes an RGBA picture centred on x, y."""
    if alpha <= 0:
        return
    mask = image.getchannel("A")
    if alpha < 1:
        mask = mask.point(lambda v: int(v * alpha))
    canvas_.paste(image, (round(x - image.width / 2), round(y - image.height / 2)), mask)


def say(canvas_, y, text, size, fill=INK, weight="Bold", alpha=1.0, x=None):
    """A centred line that rises a little while it fades in; long lines shrink."""
    if alpha <= 0:
        return
    w = canvas_.width
    face = font(size, weight)
    while face.getlength(text) > w * 0.9 and size > 12:
        size -= 2
        face = font(size, weight)
    layer = Image.new("RGBA", (int(face.getlength(text)) + 8, int(size * 1.5)))
    ImageDraw.Draw(layer).text((4, 4), text, font=face, fill=fill)
    put(canvas_, layer, w / 2 if x is None else x, y + (1 - alpha) * 30, alpha)


def film(words, pages, w, h):
    """The scenes: how long each lasts and what it looks like after t seconds."""
    tall = h > w
    u = min(w, h) / 1080 * (1.1 if h > w else 1)  # one unit, so both shapes have text of the same size
    px = lambda v: round(v * u)
    garbled, fixed = pages["garbled"], pages["fixed"]
    box = dict(width=w * (0.96 if tall else 0.7), height=h * 0.66)
    bad, good = sheet(garbled, **box), sheet(fixed, **box)

    def hook(t):
        c = backdrop(w, h).copy()
        wipe = ease((t - 3.2) / 1.1)
        zoom = 1 + 0.04 * min(t, 8) / 8
        size = lambda im: im.resize((round(im.width * zoom), round(im.height * zoom)), Image.BILINEAR)
        front = size(bad)
        if wipe > 0:  # the good page takes over from the left
            cut = round(front.width * wipe)
            front = front.copy()
            front.paste(size(good).crop((0, 0, cut, front.height)), (0, 0))
            if wipe < 1:
                ImageDraw.Draw(front).rectangle((cut - 4, 40, cut + 4, front.height - 40), fill=GREEN)
        put(c, front, w / 2, h * 0.56, ease(t / 0.4))
        say(c, h * 0.11, words["hook"], px(72), AMBER, alpha=ease(t / 0.4) * (1 - ease((t - 3.0) / 0.3)))
        say(c, h * 0.11, words["fixed"], px(72), GREEN, alpha=ease((t - 4.0) / 0.4))
        say(c, h * 0.91, words["without"], px(30), DIM, "Medium", ease((t - 0.6) / 0.4) * (1 - ease((t - 3.0) / 0.3)))
        return c

    def title(t):
        c = backdrop(w, h).copy()
        say(c, h * 0.40, "topdf", px(200), INK, "ExtraBold", ease(t / 0.5))
        say(c, h * 0.55, words["sub"], px(46), INK, "Medium", ease((t - 0.3) / 0.5))
        kinds = [".docx", ".doc", ".xlsx", ".xls", ".pptx", ".ppt", ".odt", ".rtf"]
        columns = 4 if tall else 8
        d = ImageDraw.Draw(c)
        for i, kind in enumerate(kinds):
            a = ease((t - 0.7 - i * 0.07) / 0.35)
            if a <= 0:
                continue
            x = w / 2 + (i % columns - (columns - 1) / 2) * px(180)
            y = h * 0.66 + (i // columns) * px(90) + (1 - a) * px(60)
            d.rounded_rectangle((x - px(75), y, x + px(75), y + px(64)), px(32), fill=PANEL, outline="#33506e", width=2)
            d.text((x, y + px(32)), kind, font=font(px(28), "Medium", True), fill=GREEN, anchor="mm")
        return c

    jobs = [("notice", "topdf thong-bao.doc thong-bao.pdf"), ("pay", "topdf bang-luong.xlsx bang-luong.pdf"), ("deck", "topdf trinh-chieu.pptx trinh-chieu.pdf")]
    spot = (w / 2, h * 0.67) if tall else (w * 0.74, h * 0.55)
    shots = {k: sheet(pages[k], width=w * (0.84 if tall else 0.42), height=h * (0.46 if tall else 0.72)) for k, _ in jobs}
    step = 3.2

    def terminal(t):
        c = backdrop(w, h).copy()
        i = min(int(t / step), len(jobs) - 1)
        local = t - i * step
        key, command = jobs[i]
        say(c, h * 0.085, words[key], px(60), alpha=ease(local / 0.35))
        d = ImageDraw.Draw(c)
        left, top, right = (px(50), h * 0.15, w - px(50)) if tall else (px(60), h * 0.22, w * 0.50)
        bottom = top + px(340)
        d.rounded_rectangle((left, top, right, bottom), px(24), fill=PANEL, outline="#2c4259", width=2)
        for n, colour in enumerate(("#ff5f57", "#febc2e", "#28c840")):
            d.ellipse((left + px(28 + n * 38), top + px(24), left + px(50 + n * 38), top + px(46)), fill=colour)
        mono = font(px(27), "Regular", True)
        for n in range(i + 1):
            y = top + px(78 + n * 86)
            typed = jobs[n][1] if n < i else command[: int(local * 34)]
            done = n < i or local > len(command) / 34 + 0.25
            d.text((left + px(30), y), "$ " + typed + ("" if done or int(t * 3) % 2 else "▌"), font=mono, fill=INK)
            if done:
                d.text((left + px(30), y + px(40)), f"✓ {pages['seconds'][jobs[n][0]]:.2f} s", font=mono, fill=GREEN)
        arrive = len(command) / 34 + 0.25
        if i > 0:
            put(c, shots[jobs[i - 1][0]], *spot, 1 - ease((local - arrive) / 0.3))
        a = ease((local - arrive) / 0.55)
        put(c, shots[key], spot[0] + (1 - a) * px(260), spot[1], a)
        return c

    def facts(t):
        c = backdrop(w, h).copy()
        for i, key in enumerate(("kinds", "none", "free")):
            a = ease((t - i * 0.9) / 0.45)
            y = h * (0.25 + 0.25 * i)
            say(c, y, words[key], px(96), GREEN if i == 0 else INK, "ExtraBold", a)
            say(c, y + px(92), words[key + "2"], px(38), DIM, "Medium", a)
        return c

    def end(t):
        c = backdrop(w, h).copy()
        say(c, h * 0.36, words["end"], px(84), INK, "ExtraBold", ease(t / 0.5))
        a = ease((t - 0.4) / 0.5)
        if a > 0:
            face = font(px(44), "Bold")
            text = "github.com/itsgiahung/topdf"
            half = face.getlength(text) / 2 + px(48)
            d = ImageDraw.Draw(c)
            d.rounded_rectangle((w / 2 - half, h * 0.50, w / 2 + half, h * 0.50 + px(110)), px(55), fill=GREEN)
            d.text((w / 2, h * 0.50 + px(55)), text, font=face, fill=BG, anchor="mm")
        say(c, h * 0.70, "Linux · Windows · macOS", px(34), DIM, "Medium", ease((t - 0.8) / 0.5))
        return c

    return [(7.0, hook), (3.2, title), (step * len(jobs) + 1.2, terminal), (4.2, facts), (4.0, end)]


def frame(scenes, t):
    """The picture at t seconds; a scene fades into the next."""
    fade = 0.35
    start = 0
    for i, (length, draw) in enumerate(scenes):
        if t < start + length or i == len(scenes) - 1:
            picture = draw(t - start)
            left = start + length - t
            if left < fade and i < len(scenes) - 1:
                picture = Image.blend(picture, scenes[i + 1][1](0.0), 1 - left / fade)
            d = ImageDraw.Draw(picture)
            total = sum(n for n, _ in scenes)
            d.rectangle((0, picture.height - 8, picture.width * t / total, picture.height), fill=GREEN)
            return picture
        start += length


def video(job):
    words, pages, w, h, out = job
    scenes = film(words, pages, w, h)
    total = sum(n for n, _ in scenes)
    ffmpeg = subprocess.Popen(["ffmpeg", "-y", "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{w}x{h}", "-r", str(FPS), "-i", "-",
                               "-c:v", "libx264", "-crf", "20", "-preset", "medium", "-pix_fmt", "yuv420p", "-movflags", "+faststart", str(out)],
                              stdin=subprocess.PIPE)
    for n in range(int(total * FPS)):
        ffmpeg.stdin.write(frame(scenes, n / FPS).tobytes())
    ffmpeg.stdin.close()
    if ffmpeg.wait():
        raise RuntimeError(f"ffmpeg failed on {out}")


def cover(words, pages):
    """A still for the head of a post."""
    w, h = 1280, 720
    c = backdrop(w, h).copy()
    say(c, 80, words["cover"], 58, INK, "ExtraBold")
    say(c, 150, words["sub"], 30, DIM, "Medium")
    for x, key, colour in ((w * 0.27, "garbled", AMBER), (w * 0.73, "fixed", GREEN)):
        put(c, sheet(pages[key], width=560, height=430), x, 440)
        ImageDraw.Draw(c).rounded_rectangle((x - 100, 605, x + 100, 649), 22, fill=colour)
        ImageDraw.Draw(c).text((x, 627), "topdf" if key == "fixed" else "LibreOffice", font=font(24, "Bold"), fill=BG, anchor="mm")
    say(c, 688, words["without"].split(":")[0], 22, DIM, "Medium")
    return c


def cropped(pdf):
    """The first page, cut below its last line."""
    out = pdf.with_suffix("")
    subprocess.run(["pdftoppm", "-png", "-r", "150", "-f", "1", "-l", "1", "-singlefile", str(pdf), str(out)], check=True)
    image = Image.open(out.with_suffix(".png")).convert("RGB")
    ink = ImageChops.invert(image).getbbox()
    if ink and ink[3] < image.height * 0.7:
        image = image.crop((0, 0, image.width, ink[3] + ink[1]))
    return image


def together(*shots):
    """Cuts pictures of one page to the same box around the writing of all of them."""
    boxes = [ImageChops.invert(shot).getbbox() for shot in shots]
    margin = shots[0].width // 25
    box = (max(min(b[0] for b in boxes) - margin, 0), max(min(b[1] for b in boxes) - margin, 0),
           min(max(b[2] for b in boxes) + margin, shots[0].width), max(b[3] for b in boxes) + margin)
    return [shot.crop(box) for shot in shots]


def gif(pages, path):
    """The short loop for the README: the terminal scene alone."""
    words = WORDS["en"]
    length, draw = film(words, pages, 1280, 720)[2]
    rate = 8
    frames = [draw(n / rate).resize((800, 450), Image.LANCZOS).quantize(96, dither=Image.Dither.NONE) for n in range(int(length * rate))]
    frames[0].save(path, save_all=True, append_images=frames[1:], duration=1000 // rate, loop=0, optimize=True)


def main(out):
    out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as tmp:
        folder = pathlib.Path(tmp)
        binary = folder / "topdf"
        subprocess.run(["go", "build", "-o", str(binary), "./cmd/topdf"], cwd=ROOT, check=True, env=dict(os.environ, CGO_ENABLED="0"))
        pages = {"seconds": {}}

        def convert(source, pdf):
            subprocess.run([str(binary), str(source), str(pdf)], check=True)  # the first run also builds the cache
            start = time.monotonic()
            subprocess.run([str(binary), str(source), str(pdf)], check=True)
            return time.monotonic() - start

        for key, name in (("notice", "thong-bao.doc"), ("pay", "bang-luong.xlsx"), ("deck", "trinh-chieu.pptx")):
            pdf = folder / (pathlib.Path(name).stem + ".pdf")
            pages["seconds"][key] = convert(SAMPLES / name, pdf)
            pages[key] = cropped(pdf)
        doc = old_doc(folder)
        convert(doc, folder / "ours.pdf")
        (folder / "theirs").mkdir()
        office(folder / "theirs", doc, "pdf")
        pages["fixed"] = cropped(folder / "ours.pdf")
        pages["garbled"] = cropped(folder / "theirs" / "don-cu.pdf")
        same = together(pages["garbled"], pages["fixed"])
        pages["garbled"], pages["fixed"] = same
        compare(pages["garbled"], pages["fixed"]).save(SAMPLES / "old-fonts.png", optimize=True)
        gif(pages, SAMPLES / "demo.gif")
        jobs = []
        for language, words in WORDS.items():
            cover(words, pages).save(out / f"cover-{language}.png", optimize=True)
            jobs += [(words, pages, 1920, 1080, out / f"demo-{language}.mp4"), (words, pages, 1080, 1920, out / f"demo-{language}-tall.mp4")]
        with multiprocessing.Pool(len(jobs)) as pool:
            pool.map(video, jobs)


def compare(left, right):
    """The two readings of one file side by side, for the README."""
    w, h = 1280, 720
    image = Image.new("RGB", (w, h), BG)
    d = ImageDraw.Draw(image)
    d.text((w / 2, 40), "Old Vietnamese fonts (.VnTime)", font=font(36, "Bold"), fill=INK, anchor="mm")
    d.text((w / 2, 84), "The same .doc on a computer without those fonts", font=font(21), fill=DIM, anchor="mm")
    for x, shot, label, colour in ((340, left, "LibreOffice", AMBER), (940, right, "topdf", GREEN)):
        d.text((x, 130), label, font=font(26, "Bold"), fill=colour, anchor="mm")
        put(image, sheet(shot, width=560, height=520), x, 430)
    return image


if __name__ == "__main__":
    main(pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve())
