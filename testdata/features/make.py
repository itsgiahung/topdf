#!/usr/bin/env python3
"""Writes the feature files of this folder: three flat OpenDocument sources made
here, so all of their content is ours, and LibreOffice's copies of them in the
other formats. Run it after a change: python3 make.py"""

import base64
import pathlib
import struct
import subprocess
import tempfile
import zlib

HERE = pathlib.Path(__file__).resolve().parent

NS = " ".join(
    f'xmlns:{k}="{v}"'
    for k, v in {
        "office": "urn:oasis:names:tc:opendocument:xmlns:office:1.0",
        "style": "urn:oasis:names:tc:opendocument:xmlns:style:1.0",
        "text": "urn:oasis:names:tc:opendocument:xmlns:text:1.0",
        "table": "urn:oasis:names:tc:opendocument:xmlns:table:1.0",
        "draw": "urn:oasis:names:tc:opendocument:xmlns:drawing:1.0",
        "fo": "urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0",
        "xlink": "http://www.w3.org/1999/xlink",
        "number": "urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0",
        "svg": "urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0",
        "presentation": "urn:oasis:names:tc:opendocument:xmlns:presentation:1.0",
        "calcext": "urn:org:documentfoundation:names:experimental:calc:xmlns:calcext:1.0",
        "of": "urn:oasis:names:tc:opendocument:xmlns:of:1.2",
        "dc": "http://purl.org/dc/elements/1.1/",
        "chart": "urn:oasis:names:tc:opendocument:xmlns:chart:1.0",
    }.items()
)


def png(w, h):
    """A small picture: a blue to orange sweep."""
    raw = b"".join(
        b"\0" + b"".join(bytes((40 + x * 200 // w, 90 + y * 100 // h, 200 - x * 150 // w)) for x in range(w))
        for y in range(h)
    )
    part = lambda k, d: struct.pack(">I", len(d)) + k + d + struct.pack(">I", zlib.crc32(k + d))
    data = b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
    return base64.b64encode(data + part(b"IDAT", zlib.compress(raw)) + part(b"IEND", b"")).decode()


PICTURE = f"<draw:image><office:binary-data>{png(60, 40)}</office:binary-data></draw:image>"


def document(kind, styles, auto, master, body):
    return (
        f'<?xml version="1.0" encoding="UTF-8"?><office:document {NS} office:version="1.3" '
        f'office:mimetype="application/vnd.oasis.opendocument.{kind}">'
        f"<office:styles>{styles}</office:styles><office:automatic-styles>{auto}</office:automatic-styles>"
        f"<office:master-styles>{master}</office:master-styles>"
        f"<office:body>{body}</office:body></office:document>"
    )


def style(name, family, props, parent=""):
    parent = f' style:parent-style-name="{parent}"' if parent else ""
    return f'<style:style style:name="{name}" style:family="{family}"{parent}>{props}</style:style>'


def tp(**a):
    return "<style:text-properties " + " ".join(f'{k.replace("__", ":").replace("_", "-")}="{v}"' for k, v in a.items()) + "/>"


def pp(extra="", **a):
    return "<style:paragraph-properties " + " ".join(f'{k.replace("__", ":").replace("_", "-")}="{v}"' for k, v in a.items()) + f">{extra}</style:paragraph-properties>"


def gp(**a):
    return "<style:graphic-properties " + " ".join(f'{k.replace("__", ":").replace("_", "-")}="{v}"' for k, v in a.items()) + "/>"


# Shapes drawn from their own outline, with every kind of step.
OUTLINES = {
    "star": ("0 0 21600 21600", "M 10800 0 L 13400 7900 21600 8250 15150 13300 17450 21600 10800 16900 4150 21600 6450 13300 0 8250 8200 7900 Z N"),
    "bezier": ("0 0 21600 21600", "M 0 10800 C 0 0 10800 0 10800 10800 10800 21600 21600 21600 21600 10800 L 21600 21600 0 21600 Z N"),
    "quad": ("0 0 21600 21600", "M 0 21600 Q 10800 0 21600 21600 Z N"),
    "arc": ("0 0 21600 21600", "U 10800 10800 10800 10800 0 360 Z N"),
    "round": ("0 0 21600 21600", "M 3600 0 X 0 3600 L 0 18000 Y 3600 21600 L 18000 21600 X 21600 18000 L 21600 3600 Y 18000 0 Z N"),
    "wedge": ("0 0 21600 21600", "M 10800 10800 A 0 0 21600 21600 21600 10800 10800 0 Z N"),
}
PRESETS = [
    "rectangle", "ellipse", "round-rectangle", "isosceles-triangle", "right-triangle", "diamond",
    "pentagon", "hexagon", "octagon", "star4", "star5", "star6", "star8", "right-arrow", "left-arrow",
    "up-arrow", "down-arrow", "trapezoid", "parallelogram", "cross", "can", "cube", "smiley", "heart",
]


def shape(i, preset, outline, style_name="gSolid", words=""):
    x, y = 1.2 + (i % 6) * 2.9, 0.4 + (i // 6) * 2.3
    view, path = outline
    text = f"<text:p>{words}</text:p>" if words else ""
    return (
        f'<draw:custom-shape draw:style-name="{style_name}" svg:width="2.4cm" svg:height="1.8cm" svg:x="{x}cm" svg:y="{y}cm">{text}'
        f'<draw:enhanced-geometry svg:viewBox="{view}" draw:type="{preset}" draw:enhanced-path="{path}"/></draw:custom-shape>'
    )


def drawings(prefix=""):
    """Every sort of drawing object, for text documents and slides alike."""
    out = [shape(i, "non-primitive", o) for i, o in enumerate(OUTLINES.values())]
    out += [shape(6 + i, p, OUTLINES["star"], ("gSolid", "gGradient", "gHatch", "gNone")[i % 4]) for i, p in enumerate(PRESETS)]
    out += [
        '<draw:rect draw:style-name="gDash" svg:width="3cm" svg:height="1cm" svg:x="1cm" svg:y="12cm"><text:p>Hộp chữ</text:p></draw:rect>',
        '<draw:ellipse draw:style-name="gSolid" svg:width="2cm" svg:height="1.4cm" svg:x="5cm" svg:y="12cm"/>',
        '<draw:circle draw:style-name="gGradient" svg:width="1.4cm" svg:height="1.4cm" svg:x="8cm" svg:y="12cm"/>',
        '<draw:line draw:style-name="gArrow" svg:x1="10cm" svg:y1="12cm" svg:x2="14cm" svg:y2="13cm"/>',
        '<draw:connector draw:style-name="gArrow" svg:x1="14cm" svg:y1="12cm" svg:x2="17cm" svg:y2="13.5cm"/>',
        '<draw:polyline draw:style-name="gNone" svg:width="3cm" svg:height="1cm" svg:x="1cm" svg:y="14cm" svg:viewBox="0 0 3000 1000" draw:points="0,0 1000,1000 2000,0 3000,1000"/>',
        '<draw:polygon draw:style-name="gSolid" svg:width="2cm" svg:height="1cm" svg:x="5cm" svg:y="14cm" svg:viewBox="0 0 2000 1000" draw:points="0,0 2000,0 1000,1000"/>',
        '<draw:path draw:style-name="gHatch" svg:width="3cm" svg:height="1.5cm" svg:x="8cm" svg:y="14cm" svg:viewBox="0 0 3000 1500" svg:d="M0 750c0-750 1000-750 1500 0s1500 750 1500 0q-200 500-700 750t-800-200h-200v-200l-100 100a300 300 0 0 1-600 0H100V900z"/>',
        '<draw:g><draw:rect draw:style-name="gSolid" svg:width="1cm" svg:height="1cm" svg:x="12cm" svg:y="14cm"/>'
        '<draw:ellipse draw:style-name="gHatch" svg:width="1cm" svg:height="1cm" svg:x="13.2cm" svg:y="14cm"/></draw:g>',
        f'<draw:frame draw:style-name="gNone" svg:width="3cm" svg:height="2cm" svg:x="15cm" svg:y="14cm">{PICTURE}</draw:frame>',
        '<draw:custom-shape draw:style-name="gText" svg:width="3cm" svg:height="1.5cm" draw:transform="rotate (0.5236) translate (2cm 17cm)">'
        '<text:p>xoay nghiêng</text:p><draw:enhanced-geometry svg:viewBox="0 0 21600 21600" draw:type="rectangle" draw:enhanced-path="M 0 0 L 21600 0 21600 21600 0 21600 Z N"/></draw:custom-shape>',
    ]
    return "".join(out)


SHAPE_STYLES = (
    '<draw:gradient draw:name="Sky" draw:style="linear" draw:start-color="#1c4e80" draw:end-color="#a5d8ff" draw:angle="300"/>'
    '<draw:hatch draw:name="Lines" draw:style="single" draw:color="#c0392b" draw:distance="0.2cm" draw:rotation="450"/>'
    '<draw:stroke-dash draw:name="Dashes" draw:dots1="1" draw:dots1-length="0.2cm" draw:distance="0.1cm"/>'
    '<draw:marker draw:name="Arrow" svg:viewBox="0 0 20 30" svg:d="M10 0l-10 30h20z"/>'
)
SHAPE_AUTO = "".join(
    style(n, "graphic", p)
    for n, p in {
        "gSolid": gp(draw__fill="solid", draw__fill_color="#2e86c1", draw__stroke="solid", svg__stroke_color="#154360", draw__opacity="80%"),
        "gGradient": gp(draw__fill="gradient", draw__fill_gradient_name="Sky", draw__stroke="none"),
        "gHatch": gp(draw__fill="hatch", draw__fill_hatch_name="Lines", draw__stroke="solid", svg__stroke_width="0.08cm", svg__stroke_color="#c0392b"),
        "gNone": gp(draw__fill="none", draw__stroke="solid", svg__stroke_color="#000000"),
        "gDash": gp(draw__fill="solid", draw__fill_color="#fcf3cf", draw__stroke="dash", draw__stroke_dash="Dashes", svg__stroke_color="#7d6608", draw__textarea_vertical_align="middle", fo__padding="0.2cm", draw__shadow="visible"),
        "gArrow": gp(draw__stroke="solid", svg__stroke_color="#117a65", draw__marker_end="Arrow", draw__marker_start="Arrow"),
        "gText": gp(draw__fill="solid", draw__fill_color="#d5f5e3", draw__textarea_vertical_align="bottom", draw__auto_grow_height="true"),
    }.items()
)


KINDS = ["bar", "line", "area", "circle", "ring", "scatter", "radar", "bubble", "bar", "bar", "bar", "bar"]


def chart(kind, i, x, y):
    """A chart with its own little table; i picks how it is dressed."""
    labels = ["Quý một", "Quý hai", "Quý ba", "Quý bốn"]
    series = [("Doanh thu", [12, 19, 15, 24]), ("Chi phí", [8, 11, 14, 13])]
    plot = [
        'chart:data-label-number="value" chart:symbol-type="automatic"', 'chart:symbol-type="named-symbol" chart:symbol-name="diamond"',
        'chart:stacked="true"', 'chart:data-label-number="percentage"', 'chart:angle-offset="90"', 'chart:symbol-type="none"',
        "", "", 'chart:vertical="true" chart:data-label-text="true"', 'chart:percentage="true"',
        'chart:stacked="true" chart:overlap="100" chart:gap-width="50"', 'chart:data-label-series="true" chart:data-label-symbol="true"',
    ][i]
    styles = style("plot", "chart", f"<style:chart-properties {plot}/>") + style(
        "s1", "chart", gp(draw__fill="solid", draw__fill_color="#c0392b", draw__stroke="dash", svg__stroke_color="#154360", svg__stroke_width="0.08cm")
    ) + style("s2", "chart", gp(draw__fill="solid", draw__fill_color="#27ae60") + tp(fo__font_size="8pt", fo__font_weight="bold")) + style(
        "ax", "chart", '<style:chart-properties chart:display-label="true" chart:logarithmic="false" chart:minimum="0" chart:maximum="30" chart:interval-major="10" style:rotation-angle="45"/>' + tp(fo__font_size="9pt")
    )
    letter = lambda n: chr(ord("B") + n)
    rows = "".join(
        f'<table:table-row><table:table-cell office:value-type="string"><text:p>{name}</text:p></table:table-cell>'
        + "".join(f'<table:table-cell office:value-type="float" office:value="{v[r]}"><text:p>{v[r]}</text:p></table:table-cell>' for _, v in series)
        + "</table:table-row>"
        for r, name in enumerate(labels)
    )
    head = "".join(f'<table:table-cell office:value-type="string"><text:p>{n}</text:p></table:table-cell>' for n, _ in series)
    table = f'<table:table table:name="local-table"><table:table-header-columns><table:table-column/></table:table-header-columns><table:table-columns><table:table-column table:number-columns-repeated="2"/></table:table-columns><table:table-header-rows><table:table-row><table:table-cell/>{head}</table:table-row></table:table-header-rows><table:table-rows>{rows}</table:table-rows></table:table>'
    ser = "".join(
        f'<chart:series chart:style-name="s{n + 1}" chart:values-cell-range-address="local-table.{letter(n)}2:.{letter(n)}5" chart:label-cell-address="local-table.{letter(n)}1" chart:class="chart:{"line" if i == 11 and n else kind}">'
        + (f'<chart:domain table:cell-range-address="local-table.B2:.B5"/>' if kind in ("scatter", "bubble") and n == 0 else "")
        + ('<chart:data-point chart:repeated="4"/>' if kind not in ("circle", "ring") else "".join(f'<chart:data-point chart:style-name="s{1 + k % 2}"/>' for k in range(4)))
        + "</chart:series>"
        for n, (name, _) in enumerate(series)
    )
    legend = ["end", "bottom", "top", "start"][i % 4]
    inner = (
        f'<chart:chart chart:class="chart:{kind}" svg:width="8cm" svg:height="5cm"><chart:title><text:p>Biểu đồ {i + 1}</text:p></chart:title>'
        + (f"<chart:subtitle><text:p>theo quý</text:p></chart:subtitle>" if i == 0 else "")
        + f'<chart:legend chart:legend-position="{legend}"/><chart:plot-area chart:style-name="plot">'
        + '<chart:axis chart:dimension="x" chart:name="primary-x"><chart:title><text:p>Quý</text:p></chart:title><chart:categories table:cell-range-address="local-table.A2:.A5"/></chart:axis>'
        + '<chart:axis chart:dimension="y" chart:name="primary-y" chart:style-name="ax"><chart:title><text:p>Triệu</text:p></chart:title><chart:grid chart:class="major"/></chart:axis>'
        + f"{ser}</chart:plot-area>{table}</chart:chart>"
    )
    doc = (
        '<office:document office:version="1.3" office:mimetype="application/vnd.oasis.opendocument.chart">'
        f"<office:automatic-styles>{styles}</office:automatic-styles><office:body><office:chart>{inner}</office:chart></office:body></office:document>"
    )
    return f'<draw:frame svg:width="8cm" svg:height="5cm" svg:x="{x}cm" svg:y="{y}cm"><draw:object>{doc}</draw:object></draw:frame>'


def text_document():
    styles = (
        SHAPE_STYLES
        + style("Standard", "paragraph", pp(fo__margin_bottom="0.2cm") + tp(style__font_name="Times New Roman", fo__font_family="Times New Roman", fo__font_size="12pt"))
        + style("Heading_20_1", "paragraph", pp(fo__margin_top="0.4cm") + tp(fo__font_size="18pt", fo__font_weight="bold", fo__color="#1c4e80"), "Standard")
        + '<text:list-style style:name="Num"><text:list-level-style-number text:level="1" style:num-suffix="." style:num-format="1"><style:list-level-properties text:space-before="0.6cm" text:min-label-width="0.6cm"/></text:list-level-style-number>'
        '<text:list-level-style-number text:level="2" style:num-suffix=")" style:num-format="a" text:display-levels="1"><style:list-level-properties text:space-before="1.2cm" text:min-label-width="0.6cm"/></text:list-level-style-number>'
        '<text:list-level-style-number text:level="3" style:num-format="i"/></text:list-style>'
        '<text:list-style style:name="Dot"><text:list-level-style-bullet text:level="1" text:bullet-char="•"><style:list-level-properties text:space-before="0.6cm" text:min-label-width="0.5cm"/></text:list-level-style-bullet>'
        '<text:list-level-style-bullet text:level="2" text:bullet-char="–"><style:list-level-properties text:space-before="1.1cm" text:min-label-width="0.5cm"/></text:list-level-style-bullet></text:list-style>'
        '<text:outline-style style:name="Outline"><text:outline-level-style text:level="1" style:num-format=""/></text:outline-style>'
    )
    looks = {
        "B": tp(fo__font_weight="bold"), "I": tp(fo__font_style="italic"),
        "U": tp(style__text_underline_style="solid", style__text_underline_type="double"),
        "S": tp(style__text_line_through_style="solid"),
        "Sup": tp(style__text_position="super 58%"), "Sub": tp(style__text_position="sub 58%"),
        "Red": tp(fo__color="#c0392b", fo__background_color="#fff200"),
        "Caps": tp(fo__font_variant="small-caps", fo__letter_spacing="0.1cm"),
        "Upper": tp(fo__text_transform="uppercase", style__text_position="10% 100%"),
    }
    auto = SHAPE_AUTO + "".join(style(n, "text", p) for n, p in looks.items())
    auto += style("Center", "paragraph", pp(fo__text_align="center"), "Standard")
    auto += style("Right", "paragraph", pp(fo__text_align="end"), "Standard")
    auto += style("Just", "paragraph", pp(fo__text_align="justify", fo__text_indent="1cm", fo__line_height="150%", fo__margin_left="0.5cm", fo__margin_right="0.5cm", fo__keep_with_next="always"), "Standard")
    auto += style("Boxed", "paragraph", pp(fo__border="0.06cm solid #1c4e80", fo__padding="0.2cm", fo__background_color="#eaf2f8"), "Standard")
    auto += style("Tabs", "paragraph", pp('<style:tab-stops><style:tab-stop style:position="6cm" style:leader-style="dotted" style:leader-text="."/><style:tab-stop style:position="11cm" style:type="center"/><style:tab-stop style:position="16cm" style:type="right"/></style:tab-stops>'), "Standard")
    auto += style("Break", "paragraph", pp(fo__break_before="page"), "Standard")
    auto += '<style:style style:name="Cols" style:family="section"><style:section-properties><style:columns fo:column-count="2" fo:column-gap="1cm"/></style:section-properties></style:style>'
    auto += style("T", "table", '<style:table-properties style:width="16cm" table:align="center"/>')
    auto += style("Col", "table-column", '<style:table-column-properties style:column-width="4cm"/>')
    auto += style("Row", "table-row", '<style:table-row-properties style:min-row-height="0.9cm" fo:keep-together="always"/>')
    auto += style("Head", "table-cell", '<style:table-cell-properties fo:background-color="#d6eaf8" fo:border="0.05cm solid #000000" style:vertical-align="middle" fo:padding="0.15cm"/>')
    auto += style("Cell", "table-cell", '<style:table-cell-properties fo:border-bottom="0.02cm solid #000000" fo:border-left="0.02cm dashed #555555" fo:border-right="0.02cm dotted #555555" fo:border-top="0.06cm double #000000" style:vertical-align="bottom" style:writing-mode="bt-lr"/>')
    auto += '<style:page-layout style:name="A4"><style:page-layout-properties fo:page-width="21cm" fo:page-height="29.7cm" fo:margin="2cm" style:footnote-max-height="0cm"/><style:header-style><style:header-footer-properties fo:min-height="1cm"/></style:header-style><style:footer-style><style:header-footer-properties fo:min-height="1cm"/></style:footer-style></style:page-layout>'
    auto += '<style:page-layout style:name="Wide"><style:page-layout-properties fo:page-width="29.7cm" fo:page-height="21cm" style:print-orientation="landscape" fo:margin="1.5cm" fo:background-color="#fdfefe"/></style:page-layout>'
    auto += '<style:style style:name="Turned" style:family="paragraph" style:parent-style-name="Standard" style:master-page-name="Land"/>'
    master = (
        '<style:master-page style:name="Standard" style:page-layout-name="A4">'
        '<style:header><text:p text:style-name="Right">CÔNG TY TNHH VÍ DỤ</text:p></style:header>'
        '<style:header-first><text:p text:style-name="Center">Trang đầu</text:p></style:header-first>'
        '<style:footer><text:p text:style-name="Center">Trang <text:page-number text:select-page="current">1</text:page-number> / <text:page-count>2</text:page-count></text:p></style:footer>'
        '<style:footer-left><text:p>Trang chẵn</text:p></style:footer-left>'
        '</style:master-page><style:master-page style:name="Land" style:page-layout-name="Wide"/>'
    )
    p = lambda words, s="Standard": f'<text:p text:style-name="{s}">{words}</text:p>'
    span = lambda s, words: f'<text:span text:style-name="{s}">{words}</text:span>'
    item = lambda words, inner="": f"<text:list-item>{p(words)}{inner}</text:list-item>"
    cell = lambda words, s="Cell", more="": f'<table:table-cell table:style-name="{s}" {more}>{p(words)}</table:table-cell>'
    body = "<office:text>"
    body += '<text:h text:style-name="Heading_20_1" text:outline-level="1">Thông báo về các tính năng</text:h>'
    body += p("Chữ " + span("B", "đậm") + ", " + span("I", "nghiêng") + ", " + span("U", "gạch dưới") + ", " + span("S", "gạch ngang") + ", E = mc" + span("Sup", "2") + ", H" + span("Sub", "2") + "O, " + span("Red", "tô nền") + ", " + span("Caps", "chữ hoa nhỏ") + " " + span("Upper", "viết hoa"))
    body += p("Đoạn căn đều hai bên có thụt đầu dòng và giãn dòng rộng. " * 4, "Just")
    body += p("Đoạn có khung và màu nền.", "Boxed") + p("Giữa trang", "Center")
    body += p("Họ tên<text:tab/>Chức vụ<text:tab/>Ký tên", "Tabs")
    body += p('Liên kết <text:a xlink:type="simple" xlink:href="https://example.org/">trang mẫu</text:a>, dấu<text:s text:c="3"/>cách, xuống<text:line-break/>dòng, <text:bookmark text:name="moc"/>đánh dấu, ngày <text:date>2026-12-23</text:date>.')
    body += p('Có chú thích<text:note text:id="f1" text:note-class="footnote"><text:note-citation>1</text:note-citation><text:note-body><text:p>Chú thích cuối trang.</text:p></text:note-body></text:note> và chú thích cuối bài<text:note text:id="e1" text:note-class="endnote"><text:note-citation>i</text:note-citation><text:note-body><text:p>Chú thích cuối bài.</text:p></text:note-body></text:note>.<office:annotation><dc:creator>An</dc:creator><text:p>Ghi chú bên lề.</text:p></office:annotation>')
    body += '<text:list text:style-name="Num">' + item("Phạm vi áp dụng", "<text:list>" + item("Phòng ban", "<text:list>" + item("Chi tiết") + "</text:list>") + item("Chi nhánh") + "</text:list>") + item("Thời gian thực hiện") + "</text:list>"
    body += '<text:list text:style-name="Dot">' + item("Gạch đầu dòng", "<text:list>" + item("Cấp hai") + "</text:list>") + "</text:list>"
    body += '<table:table table:name="Bang" table:style-name="T"><table:table-column table:style-name="Col" table:number-columns-repeated="4"/>'
    body += '<table:table-header-rows><table:table-row table:style-name="Row">' + cell("Họ và tên", "Head", 'table:number-rows-spanned="2"') + cell("Kết quả", "Head", 'table:number-columns-spanned="3"') + "<table:covered-table-cell/>" * 2 + "</table:table-row>"
    body += '<table:table-row table:style-name="Row"><table:covered-table-cell/>' + cell("Toán", "Head") + cell("Lý", "Head") + cell("Hóa", "Head") + "</table:table-row></table:table-header-rows>"
    for name, a, b, c in (("Nguyễn Thị Ngọc Ánh", 9, 8, 10), ("Trần Đức Hùng", 7, 6, 8), ("Lê Hoàng Yến", 5, 9, 7)):
        body += '<table:table-row table:style-name="Row">' + cell(name) + cell(a) + cell(b) + cell(c) + "</table:table-row>"
    body += "</table:table>"
    body += p(f'Ảnh trong dòng: <draw:frame draw:style-name="gNone" text:anchor-type="as-char" svg:width="2cm" svg:height="1.3cm">{PICTURE}</draw:frame> và khung chữ <draw:frame draw:style-name="gDash" text:anchor-type="paragraph" svg:width="4cm" svg:x="11cm" svg:y="0cm"><draw:text-box fo:min-height="1.2cm"><text:p>Lưu ý quan trọng</text:p></draw:text-box></draw:frame>')
    body += '<text:section text:style-name="Cols" text:name="HaiCot">' + p("Nội dung chia hai cột để kiểm tra. " * 12) + "</text:section>"
    body += p(drawings().replace("<draw:g>", '<draw:g text:anchor-type="paragraph">'), "Break")
    body += p("Trang ngang bắt đầu ở đây.", "Turned")
    return document("text", styles, auto, master, body + "</office:text>")


def spreadsheet():
    num = lambda n, inner: f'<number:number-style style:name="{n}">{inner}</number:number-style>'
    styles = (
        style("Default", "table-cell", tp(style__font_name="Arial", fo__font_family="Arial", fo__font_size="10pt"))
        + style("Good", "table-cell", '<style:table-cell-properties fo:background-color="#d5f5e3"/>' + tp(fo__color="#1e8449", fo__font_weight="bold"), "Default")
        + style("Bad", "table-cell", '<style:table-cell-properties fo:background-color="#fadbd8"/>' + tp(fo__color="#c0392b", fo__font_style="italic"), "Default")
    )
    auto = num("N2", '<number:number number:decimal-places="2" number:min-integer-digits="1" number:grouping="true"/>')
    auto += '<number:currency-style style:name="VND"><number:number number:decimal-places="0" number:min-integer-digits="1" number:grouping="true"/><number:text> </number:text><number:currency-symbol>đ</number:currency-symbol></number:currency-style>'
    auto += '<number:percentage-style style:name="Pct"><number:number number:decimal-places="1" number:min-integer-digits="1"/><number:text>%</number:text></number:percentage-style>'
    auto += '<number:date-style style:name="Date"><number:day number:style="long"/><number:text>/</number:text><number:month number:style="long"/><number:text>/</number:text><number:year number:style="long"/></number:date-style>'
    auto += '<number:date-style style:name="Long"><number:day-of-week number:style="long"/><number:text>, </number:text><number:day/><number:text> </number:text><number:month number:textual="true" number:style="long"/></number:date-style>'
    auto += '<number:time-style style:name="Time"><number:hours/><number:text>:</number:text><number:minutes number:style="long"/><number:text>:</number:text><number:seconds number:style="long"/><number:text> </number:text><number:am-pm/></number:time-style>'
    auto += num("Sci", '<number:scientific-number number:decimal-places="2" number:min-integer-digits="1" number:min-exponent-digits="2"/>')
    auto += num("Frac", '<number:fraction number:min-integer-digits="0" number:min-numerator-digits="1" number:min-denominator-digits="1"/>')
    auto += '<number:boolean-style style:name="Bool"><number:boolean/></number:boolean-style>'
    cs = lambda n, data: f'<style:style style:name="c{n}" style:family="table-cell" style:parent-style-name="Default" style:data-style-name="{n}"/>'
    auto += "".join(cs(n, n) for n in ("N2", "VND", "Pct", "Date", "Long", "Time", "Sci", "Frac", "Bool"))
    auto += style("Title", "table-cell", '<style:table-cell-properties style:vertical-align="middle"/>' + pp(fo__text_align="center") + tp(fo__font_size="16pt", fo__font_weight="bold", fo__color="#1c4e80"), "Default")
    auto += style("Head", "table-cell", '<style:table-cell-properties fo:background-color="#1c4e80" fo:border="0.02cm solid #000000" fo:wrap-option="wrap" style:vertical-align="middle"/>' + pp(fo__text_align="center") + tp(fo__color="#ffffff", fo__font_weight="bold"), "Default")
    auto += style("Box", "table-cell", '<style:table-cell-properties fo:border="0.02cm solid #7f8c8d"/>', "Default")
    auto += style("Turned", "table-cell", '<style:table-cell-properties style:rotation-angle="90" fo:border-bottom="0.06cm double #000000"/>', "Default")
    auto += style("Under", "table-cell", tp(style__text_underline_style="solid", style__text_line_through_style="solid", style__text_position="super 58%"), "Default")
    auto += style("Shrink", "table-cell", '<style:table-cell-properties style:shrink-to-fit="true" style:diagonal-bl-tr="0.02cm solid #000000"/>' + pp(fo__margin_left="0.3cm", fo__text_align="start"), "Default")
    for n, w in (("narrow", "1.2cm"), ("col", "3cm"), ("wide", "5cm")):
        auto += style(n, "table-column", f'<style:table-column-properties style:column-width="{w}"/>')
    auto += style("tall", "table-row", '<style:table-row-properties style:row-height="1.1cm"/>')
    auto += style("brk", "table-row", '<style:table-row-properties fo:break-before="page"/>')
    auto += style("ta", "table", '<style:table-properties table:display="true"/>')
    auto += style("land", "table", "<style:table-properties/>").replace('style:family="table"', 'style:family="table" style:master-page-name="Land"')
    auto += '<style:page-layout style:name="P"><style:page-layout-properties fo:page-width="21cm" fo:page-height="29.7cm" fo:margin="1.5cm" style:table-centering="horizontal"/><style:header-style/><style:footer-style/></style:page-layout>'
    auto += '<style:page-layout style:name="L"><style:page-layout-properties fo:page-width="29.7cm" fo:page-height="21cm" style:print-orientation="landscape" style:scale-to-X="1" style:scale-to-Y="0" style:print="grid headers objects" style:print-page-order="ltr"/></style:page-layout>'
    master = (
        '<style:master-page style:name="Default" style:page-layout-name="P"><style:header><style:region-left><text:p><text:sheet-name>Tên</text:sheet-name></text:p></style:region-left><style:region-center><text:p><text:title>Sổ</text:title></text:p></style:region-center><style:region-right><text:p><text:date/> <text:time/></text:p></style:region-right></style:header>'
        '<style:footer><text:p>Trang <text:page-number>1</text:page-number>/<text:page-count>1</text:page-count></text:p></style:footer></style:master-page>'
        '<style:master-page style:name="Land" style:page-layout-name="L"/>'
    )

    def cell(v="", s="Box", formula="", spans="", note=""):
        f = ' table:formula="of:=' + formula.replace('"', "&quot;") + '"' if formula else ""
        kind, shown = "", v
        if isinstance(v, bool):
            kind, shown = f' office:value-type="boolean" office:boolean-value="{str(v).lower()}"', str(v).upper()
        elif isinstance(v, (int, float)):
            kind = f' office:value-type="float" office:value="{v}"'
        elif v:
            kind = ' office:value-type="string"'
        note = f"<office:annotation><text:p>{note}</text:p></office:annotation>" if note else ""
        return f'<table:table-cell table:style-name="{s}"{kind}{f}{spans}>{note}<text:p>{shown}</text:p></table:table-cell>'

    row = lambda cells, s="": "<table:table-row" + (f' table:style-name="{s}"' if s else "") + ">" + "".join(cells) + "</table:table-row>"
    covered = lambda n: f'<table:covered-table-cell table:number-columns-repeated="{n}"/>'

    pay = '<table:table table:name="Luong" table:style-name="ta" table:print-ranges="Luong.A1:Luong.H16">'
    pay += '<table:table-column table:style-name="narrow"/><table:table-column table:style-name="wide"/><table:table-column table:style-name="col" table:number-columns-repeated="6"/>'
    pay += row([cell("BẢNG LƯƠNG THÁNG 12/2026", "Title", spans=' table:number-columns-spanned="8" table:number-rows-spanned="1"'), covered(7)], "tall")
    pay += "<table:table-header-rows>" + row([cell(h, "Head") for h in ("STT", "Họ và tên", "Lương cơ bản", "Ngày công", "Thưởng", "Thực lĩnh", "Tỉ lệ", "Đánh giá")], "tall") + "</table:table-header-rows>"
    people = [("Nguyễn Thị Ngọc Ánh", 9500000, 26, 1500000), ("Trần Đức Hùng", 8200000, 24, 700000), ("Lê Hoàng Yến", 12000000, 25, 2500000),
              ("Phạm Minh Khôi", 7000000, 18, 0), ("Vũ Thu Hà", 10500000, 26, 1800000), ("Đặng Quốc Bảo", 6800000, 22, 300000),
              ("Bùi Lan Phương", 9900000, 26, 1200000), ("Hoàng Văn Nam", 8800000, 20, 500000)]
    for i, (name, base, days, bonus) in enumerate(people):
        r = i + 3
        total = base * days // 26 + bonus
        pay += row([cell(i + 1), cell(name, note="Nhân viên mới" if i == 3 else ""), cell(base, "cVND"), cell(days), cell(bonus, "cVND"),
                    cell(total, "cVND", f"[.C{r}]*[.D{r}]/26+[.E{r}]"), cell(round(total / 70000000, 4), "cPct", f"[.F{r}]/SUM([.F$3:.F$10])"),
                    cell("Tốt" if days >= 24 else "Cần cố gắng", "Box", f'IF([.D{r}]&gt;=24;"Tốt";"Cần cố gắng")')])
    pay += row([cell("", "Head"), cell("Tổng cộng", "Head"), cell(72700000, "cVND", "SUM([.C3:.C10])"), cell(23.4, "cN2", "AVERAGE([.D3:.D10])"),
                cell(2500000, "cVND", "MAX([.E3:.E10])"), cell(6800000, "cVND", "MIN([.C3:.C10])"), cell(8, "Box", "COUNT([.A3:.A10])"), cell(8, "Box", "COUNTA([.B3:.B10])")])
    pay += row([cell("Số người đạt", spans=' table:number-columns-spanned="2"'), covered(1), cell(5, "Box", 'COUNTIF([.H3:.H10];"Tốt")'), cell(1, "Box", "PRODUCT([.A3:.A4])"), cell(2, "Box", "SUBTOTAL(9;[.A3:.A4])"), cell(True, "cBool", "AND(1&lt;2;2&lt;=2;3&gt;1;1&lt;&gt;2)"), cell("Lương: 2", "Box", '"Lương: "&amp;(1+2*3-10/2)^1'), cell(-5, "Box", "-5")])
    pay += f'<table:table-row><table:table-cell><draw:frame svg:width="4cm" svg:height="2.6cm" svg:x="0.2cm" svg:y="0.3cm">{PICTURE}</draw:frame></table:table-cell></table:table-row>'
    fmt = lambda target, inner: f'<calcext:conditional-format calcext:target-range-address="{target}">{inner}</calcext:conditional-format>'
    base = 'calcext:base-cell-address="Luong.A3"'
    cond = lambda value, s="Good": f'<calcext:condition calcext:apply-style-name="{s}" calcext:value="{value.replace(chr(34), "&quot;")}" {base}/>'
    entry = lambda kind, value, extra="": f'<calcext:{"color-scale-entry" if "color" in extra else "formatting-entry"} calcext:type="{kind}" calcext:value="{value}" {extra}/>'
    scale = "<calcext:color-scale>" + entry("minimum", 0, 'calcext:color="#f8696b"') + entry("percentile", 50, 'calcext:color="#ffeb84"') + entry("maximum", 0, 'calcext:color="#63be7b"') + "</calcext:color-scale>"
    bar = '<calcext:data-bar calcext:positive-color="#638ec6" calcext:negative-color="#ff0000">' + entry("auto-minimum", 0) + entry("auto-maximum", 0) + "</calcext:data-bar>"
    icons = '<calcext:icon-set calcext:icon-set-type="3TrafficLights1">' + entry("percent", 0) + entry("percent", 33) + entry("number", 24) + "</calcext:icon-set>"
    pay += "<calcext:conditional-formats>"
    pay += fmt("Luong.F3:Luong.F10", scale) + fmt("Luong.E3:Luong.E10", bar) + fmt("Luong.D3:Luong.D10", icons)
    pay += fmt("Luong.C3:Luong.C10", cond("&gt;10000000") + cond("&lt;7000000", "Bad") + cond("between(8000000,9000000)", "Bad") + cond("not-between(1,99999999)") + cond("=9500000") + cond("!=1", "Good"))
    pay += fmt("Luong.H3:Luong.H10", cond('begins-with("T")') + cond('contains-text("cố")', "Bad") + cond('ends-with("g")') + cond('not-contains-text("z")'))
    pay += fmt("Luong.B3:Luong.B10", cond("duplicate") + cond("unique") + cond("formula-is([.$D3]&gt;25)"))
    pay += fmt("Luong.G3:Luong.G10", cond("top-elements(3)") + cond("bottom-percent(20)", "Bad") + cond("above-average") + cond("below-average", "Bad") + cond("is-error") + cond("is-no-error"))
    pay += fmt("Luong.A3:Luong.A10", '<calcext:date-is calcext:style="Good" calcext:date="today"/>')
    pay += "</calcext:conditional-formats></table:table>"

    kinds = '<table:table table:name="Dinh dang" table:style-name="land"><table:table-column table:style-name="wide"/><table:table-column table:style-name="col" table:number-columns-repeated="9"/><table:table-column table:visibility="collapse"/>'
    values = [("Số", 1234567.891, "cN2"), ("Âm", -42.5, "cN2"), ("Tiền", 1500000, "cVND"), ("Phần trăm", 0.256, "cPct"), ("Ngày", 46379, "cDate"),
              ("Ngày dài", 46379, "cLong"), ("Giờ", 0.6789, "cTime"), ("Khoa học", 123456, "cSci"), ("Phân số", 0.75, "cFrac"), ("Đúng sai", True, "cBool")]
    for label, v, s in values:
        kinds += row([cell(label), cell(v, s), cell("chữ dài không xuống dòng được tràn sang ô bên cạnh", "Default")])
    kinds += row([cell("Xoay dọc", "Turned"), cell("Gạch", "Under"), cell("co chữ cho vừa ô này nhé", "Shrink")], "tall")
    kinds += '<table:table-row table:visibility="collapse">' + cell("dòng ẩn") + "</table:table-row>"
    kinds += row([cell("Sang trang mới")], "brk")
    for i in range(60):
        kinds += row([cell(i)] + [cell((i * 7 + j) % 100) for j in range(9)])
    kinds += "</table:table>"
    graphs = '<table:table table:name="Bieu do" table:style-name="ta"><table:table-column table:number-columns-repeated="8" table:style-name="col"/><table:table-row><table:table-cell><text:p>Các loại biểu đồ</text:p>'
    graphs += "".join(chart(k, i, 0.2 + (i % 2) * 9, 0.8 + (i // 2) * 5.4) for i, k in enumerate(KINDS))
    graphs += "</table:table-cell></table:table-row></table:table>"
    names = '<table:named-expressions><table:named-range table:name="Tong" table:base-cell-address="$Luong.$A$1" table:cell-range-address="$Luong.$C$3:.$C$10"/></table:named-expressions>'
    return document("spreadsheet", styles, auto, master, "<office:spreadsheet>" + pay + kinds + graphs + names + "</office:spreadsheet>")


def presentation():
    styles = SHAPE_STYLES + '<style:presentation-page-layout style:name="AL1T0"/>'
    styles += style("Default-title", "presentation", gp(draw__fill="none", draw__stroke="none") + tp(fo__font_size="32pt", fo__font_weight="bold", fo__color="#ffffff", fo__font_family="Arial"))
    styles += style("Default-outline1", "presentation", gp(draw__fill="none", draw__stroke="none") + tp(fo__font_size="22pt", fo__color="#1b2631", fo__font_family="Arial"))
    auto = SHAPE_AUTO
    auto += style("dp", "drawing-page", '<style:drawing-page-properties presentation:display-page-number="true" presentation:display-footer="true" presentation:display-date-time="true"/>')
    auto += style("band", "graphic", gp(draw__fill="gradient", draw__fill_gradient_name="Sky", draw__stroke="none"))
    auto += style("dpPlain", "drawing-page", '<style:drawing-page-properties draw:fill="solid" draw:fill-color="#fef9e7" presentation:transition-type="automatic"/>')
    auto += style("T", "table-cell", '<style:graphic-properties draw:fill="solid" draw:fill-color="#d6eaf8"/><loext:none xmlns:loext="urn:org:documentfoundation:names:experimental:office:xmlns:loext:1.0"/>')
    auto += style("co", "table-column", '<style:table-column-properties style:column-width="7cm"/>')
    auto += style("ro", "table-row", '<style:table-row-properties style:row-height="1.4cm"/>')
    auto += '<text:list-style style:name="Num"><text:list-level-style-number text:level="1" style:num-format="1" style:num-suffix="."><style:list-level-properties text:space-before="0cm" text:min-label-width="1cm"/></text:list-level-style-number></text:list-style>'
    auto += '<text:list-style style:name="Dot"><text:list-level-style-bullet text:level="1" text:bullet-char="•"><style:list-level-properties text:min-label-width="0.8cm"/><style:text-properties fo:color="#d35400" fo:font-size="80%"/></text:list-level-style-bullet>'
    auto += '<text:list-level-style-bullet text:level="2" text:bullet-char="–"><style:list-level-properties text:space-before="0.8cm" text:min-label-width="0.8cm"/></text:list-level-style-bullet></text:list-style>'
    auto += style("P", "paragraph", pp(fo__margin_top="0.3cm", fo__line_height="110%", fo__text_align="start"))
    auto += style("C", "paragraph", pp(fo__text_align="center"))
    auto += style("Em", "text", tp(fo__font_weight="bold", fo__font_style="italic", fo__color="#c0392b", style__text_underline_style="solid"))
    auto += style("Pow", "text", tp(style__text_position="super 58%", style__text_line_through_style="solid", fo__font_variant="small-caps"))
    auto += '<style:page-layout style:name="S"><style:page-layout-properties fo:page-width="28cm" fo:page-height="21cm" style:print-orientation="landscape"/></style:page-layout>'
    master = (
        '<style:master-page style:name="Default" style:page-layout-name="S" draw:style-name="dp">'
        '<draw:rect draw:style-name="band" svg:width="28cm" svg:height="3.6cm" svg:x="0cm" svg:y="0cm"/>'
        '<draw:frame presentation:class="title" presentation:style-name="Default-title" svg:width="25cm" svg:height="2.6cm" svg:x="1.5cm" svg:y="0.5cm" presentation:placeholder="true"><draw:text-box/></draw:frame>'
        '<draw:frame presentation:class="outline" presentation:style-name="Default-outline1" svg:width="25cm" svg:height="14cm" svg:x="1.5cm" svg:y="4.6cm" presentation:placeholder="true"><draw:text-box/></draw:frame>'
        '<draw:frame presentation:class="page-number" svg:width="4cm" svg:height="1cm" svg:x="23cm" svg:y="19.6cm"><draw:text-box><text:p><text:page-number>số</text:page-number></text:p></draw:text-box></draw:frame>'
        "</style:master-page>"
    )
    title = lambda words: f'<draw:frame presentation:class="title" presentation:style-name="Default-title" svg:width="25cm" svg:height="2.6cm" svg:x="1.5cm" svg:y="0.5cm"><draw:text-box><text:p>{words}</text:p></draw:text-box></draw:frame>'
    outline = lambda inner, w="25cm", x="1.5cm": f'<draw:frame presentation:class="outline" presentation:style-name="Default-outline1" svg:width="{w}" svg:height="13cm" svg:x="{x}" svg:y="4.6cm"><draw:text-box>{inner}</draw:text-box></draw:frame>'
    item = lambda words, inner="": f'<text:list-item><text:p text:style-name="P">{words}</text:p>{inner}</text:list-item>'
    lst = lambda s, inner: f'<text:list text:style-name="{s}">{inner}</text:list>'
    notes = '<presentation:notes><draw:frame presentation:class="notes" svg:width="18cm" svg:height="10cm" svg:x="2cm" svg:y="14cm"><draw:text-box><text:p>Ghi chú cho người trình bày.</text:p></draw:text-box></draw:frame></presentation:notes>'
    page = lambda n, inner, s="dp": f'<draw:page draw:name="page{n}" draw:style-name="{s}" draw:master-page-name="Default">{inner}</draw:page>'

    one = title("Kế hoạch năm 2027") + outline(lst("Dot", item("Mục tiêu " + '<text:span text:style-name="Em">quan trọng</text:span>', lst("Dot", item("Chi tiết cấp hai"))) + item("Ngân sách 2<text:span text:style-name=\"Pow\">tỷ</text:span> đồng") + item('Xem <text:a xlink:type="simple" xlink:href="https://example.org/">trang mẫu</text:a><text:line-break/>dòng tiếp theo')), "14cm")
    one += f'<draw:frame svg:width="9cm" svg:height="6cm" svg:x="17cm" svg:y="6cm">{PICTURE}</draw:frame>' + notes
    two = title("Các bước thực hiện") + outline(lst("Num", item("Khảo sát") + item("Triển khai") + item("Đánh giá")), "10cm")
    cell = lambda words: f'<table:table-cell table:style-name="T"><text:p text:style-name="C">{words}</text:p></table:table-cell>'
    two += '<draw:frame svg:width="14cm" svg:height="6cm" svg:x="12cm" svg:y="6cm"><table:table><table:table-column table:style-name="co" table:number-columns-repeated="2"/>'
    two += '<table:table-row table:style-name="ro"><table:table-cell table:style-name="T" table:number-columns-spanned="2"><text:p>Tiến độ theo quý</text:p></table:table-cell><table:covered-table-cell/></table:table-row>'
    for q, v in (("Quý 1", "25%"), ("Quý 2", "50%"), ("Quý 3", "100%")):
        two += '<table:table-row table:style-name="ro">' + cell(q) + cell(v) + "</table:table-row>"
    two += "</table:table></draw:frame>"
    graphs = "".join(
        page(4 + n, title(f"Biểu đồ, trang {n + 1}") + "".join(chart(KINDS[i], i, 1.5 + (i % 2) * 13, 4.5 + (i % 4 // 2) * 7) for i in range(n * 4, n * 4 + 4)))
        for n in range(3)
    )
    body = "<office:presentation>" + page(1, one) + page(2, two) + page(3, drawings(), "dpPlain") + graphs + "</office:presentation>"
    return document("presentation", styles, auto, master, body)


def convert(source, to, profile):
    subprocess.run(
        ["soffice", f"-env:UserInstallation=file://{profile}", "--headless", "--convert-to", to, "--outdir", str(HERE), str(source)],
        check=True, stdout=subprocess.DEVNULL,
    )


def main():
    with tempfile.TemporaryDirectory() as tmp:
        tmp = pathlib.Path(tmp)
        for name, text, formats in (
            ("features.fodt", text_document(), ["odt", "docx", "doc", "rtf"]),
            ("features.fods", spreadsheet(), ["ods", "xlsx", "xls"]),
            ("features.fodp", presentation(), ["odp", "pptx", "ppt"]),
        ):
            source = tmp / name
            source.write_text(text, encoding="utf-8")
            for to in formats:
                convert(source, to, tmp / "profile")


if __name__ == "__main__":
    main()
