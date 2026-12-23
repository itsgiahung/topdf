#!/usr/bin/env python3
"""Writes the three sample files of this folder, all of their content made up
here. Needs LibreOffice. Run: python3 -B make.py"""

import pathlib
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent.parent / "testdata" / "features"))
import make as m  # noqa: E402  the helpers that write flat OpenDocument

BLUE = "#1f4e79"

PEOPLE = [
    ("Nguyễn Thị Ngọc Ánh", "Kế toán", 26, 9500000, 1500000),
    ("Trần Đức Hùng", "Kinh doanh", 24, 8200000, 700000),
    ("Lê Hoàng Yến", "Thiết kế", 25, 12000000, 2500000),
    ("Phạm Minh Khôi", "Kỹ thuật", 18, 7000000, 0),
    ("Vũ Thu Hà", "Kinh doanh", 26, 10500000, 1800000),
    ("Đặng Quốc Bảo", "Kỹ thuật", 22, 6800000, 300000),
    ("Bùi Lan Phương", "Nhân sự", 26, 9900000, 1200000),
    ("Hoàng Văn Nam", "Kho vận", 20, 8800000, 500000),
    ("Đỗ Gia Linh", "Thiết kế", 25, 11200000, 900000),
    ("Ngô Tiến Đạt", "Kế toán", 23, 9100000, 400000),
]

QUARTERS = [("Quý 1", 420, 310), ("Quý 2", 515, 342), ("Quý 3", 488, 365), ("Quý 4", 640, 401)]


def bars(width, height, x, y, title, size=10):
    """A column chart of the quarters."""
    text = m.tp(fo__font_size=f"{size}pt", fo__font_family="Arial")
    styles = (
        m.style("plot", "chart", "<style:chart-properties/>")
        + m.style("in", "chart", m.gp(draw__fill="solid", draw__fill_color=BLUE, draw__stroke="none") + text)
        + m.style("out", "chart", m.gp(draw__fill="solid", draw__fill_color="#e8913a", draw__stroke="none") + text)
        + m.style("t", "chart", '<style:chart-properties chart:display-label="true"/>' + text)
        + m.style("head", "chart", m.tp(fo__font_size=f"{size + 3}pt", fo__font_weight="bold", fo__color=BLUE))
    )
    number = lambda v: f'<table:table-cell office:value-type="float" office:value="{v}"><text:p>{v}</text:p></table:table-cell>'
    word = lambda v: f'<table:table-cell office:value-type="string"><text:p>{v}</text:p></table:table-cell>'
    rows = "".join(f"<table:table-row>{word(q)}{number(a)}{number(b)}</table:table-row>" for q, a, b in QUARTERS)
    table = (
        '<table:table table:name="local-table"><table:table-header-columns><table:table-column/></table:table-header-columns>'
        '<table:table-columns><table:table-column table:number-columns-repeated="2"/></table:table-columns>'
        f"<table:table-header-rows><table:table-row><table:table-cell/>{word('Doanh thu')}{word('Chi phí')}</table:table-row></table:table-header-rows>"
        f"<table:table-rows>{rows}</table:table-rows></table:table>"
    )
    series = "".join(
        f'<chart:series chart:style-name="{s}" chart:class="chart:bar" chart:values-cell-range-address="local-table.{c}2:.{c}5" chart:label-cell-address="local-table.{c}1"><chart:data-point chart:repeated="4"/></chart:series>'
        for s, c in (("in", "B"), ("out", "C"))
    )
    inner = (
        f'<chart:chart chart:class="chart:bar" svg:width="{width}cm" svg:height="{height}cm">'
        f'<chart:title chart:style-name="head"><text:p>{title}</text:p></chart:title>'
        '<chart:legend chart:legend-position="bottom" chart:style-name="t"/><chart:plot-area chart:style-name="plot">'
        '<chart:axis chart:dimension="x" chart:name="primary-x" chart:style-name="t"><chart:categories table:cell-range-address="local-table.A2:.A5"/></chart:axis>'
        '<chart:axis chart:dimension="y" chart:name="primary-y" chart:style-name="t"><chart:grid chart:class="major"/></chart:axis>'
        f"{series}</chart:plot-area>{table}</chart:chart>"
    )
    doc = (
        '<office:document office:version="1.3" office:mimetype="application/vnd.oasis.opendocument.chart">'
        f"<office:automatic-styles>{styles}</office:automatic-styles><office:body><office:chart>{inner}</office:chart></office:body></office:document>"
    )
    return f'<draw:frame svg:width="{width}cm" svg:height="{height}cm" svg:x="{x}cm" svg:y="{y}cm" text:anchor-type="paragraph"><draw:object>{doc}</draw:object></draw:frame>'


def notice():
    font = m.tp(fo__font_family="Times New Roman", fo__font_size="13pt")
    styles = m.style("Standard", "paragraph", m.pp(fo__margin_bottom="0.18cm", fo__line_height="115%") + font)
    styles += (
        '<text:list-style style:name="Num"><text:list-level-style-number text:level="1" style:num-suffix="." style:num-format="1">'
        '<style:list-level-properties text:space-before="1cm" text:min-label-width="0.7cm"/></text:list-level-style-number></text:list-style>'
    )
    auto = m.style("C", "paragraph", m.pp(fo__text_align="center", fo__margin_bottom="0cm"), "Standard")
    auto += m.style("R", "paragraph", m.pp(fo__text_align="end"), "Standard")
    auto += m.style("J", "paragraph", m.pp(fo__text_align="justify", fo__text_indent="1.2cm"), "Standard")
    auto += m.style("Head", "paragraph", m.pp(fo__text_align="center", fo__margin_top="0.5cm", fo__margin_bottom="0.1cm") + m.tp(fo__font_size="16pt", fo__font_weight="bold"), "Standard")
    auto += m.style("B", "text", m.tp(fo__font_weight="bold"))
    auto += m.style("S", "text", m.tp(fo__font_weight="bold", fo__font_size="11.5pt"))
    auto += m.style("A", "paragraph", m.pp(fo__text_align="justify", fo__text_indent="1.2cm", fo__margin_top="0.35cm"), "Standard")
    auto += m.style("I", "text", m.tp(fo__font_style="italic"))
    auto += m.style("T", "table", '<style:table-properties style:width="17cm" table:align="center"/>')
    auto += m.style("half", "table-column", '<style:table-column-properties style:column-width="8.5cm"/>')
    for n, w in (("a", "1.6cm"), ("b", "8cm"), ("c", "7.4cm")):
        auto += m.style(n, "table-column", f'<style:table-column-properties style:column-width="{w}"/>')
    auto += m.style("H", "table-cell", '<style:table-cell-properties fo:background-color="#dce6f2" fo:border="0.02cm solid #000000" fo:padding="0.12cm"/>')
    auto += m.style("D", "table-cell", '<style:table-cell-properties fo:border="0.02cm solid #000000" fo:padding="0.12cm"/>')
    auto += '<style:page-layout style:name="A4"><style:page-layout-properties fo:page-width="21cm" fo:page-height="29.7cm" fo:margin="2cm"/></style:page-layout>'
    master = '<style:master-page style:name="Standard" style:page-layout-name="A4"/>'
    p = lambda words, s="Standard": f'<text:p text:style-name="{s}">{words}</text:p>'
    b = lambda words: f'<text:span text:style-name="B">{words}</text:span>'
    i = lambda words: f'<text:span text:style-name="I">{words}</text:span>'
    cell = lambda words, s="D", para="Standard": f'<table:table-cell table:style-name="{s}">{p(words, para)}</table:table-cell>'
    plain = lambda inner: f"<table:table-cell>{inner}</table:table-cell>"
    row = lambda *c: "<table:table-row>" + "".join(c) + "</table:table-row>"
    body = '<office:text><table:table table:name="top" table:style-name="T"><table:table-column table:style-name="half" table:number-columns-repeated="2"/>'
    body += row(
        plain(p("CÔNG TY TNHH VÍ DỤ", "C") + p(b("PHÒNG HÀNH CHÍNH"), "C") + p("Số: 12/TB-HC", "C")),
        plain(p('<text:span text:style-name="S">CỘNG HÒA XÃ HỘI CHỦ NGHĨA VIỆT NAM</text:span>', "C") + p(b("Độc lập - Tự do - Hạnh phúc"), "C") + p(i("Cần Thơ, ngày 23 tháng 12 năm 2026"), "C")),
    )
    body += "</table:table>"
    body += p("THÔNG BÁO", "Head") + p(b("Về lịch nghỉ Tết Dương lịch và trực cơ quan"), "C")
    body += p(i("Kính gửi:") + " Toàn thể cán bộ, nhân viên công ty.", "J")
    body += p("Căn cứ Bộ luật Lao động và kế hoạch sản xuất, kinh doanh năm 2027, Phòng Hành chính thông báo lịch nghỉ và phân công trực như sau để các phòng, ban chủ động sắp xếp công việc.", "J")
    item = lambda words: f"<text:list-item>{p(words)}</text:list-item>"
    body += '<text:list text:style-name="Num">'
    body += item(b("Thời gian nghỉ:") + " từ thứ Sáu ngày 01/01/2027 đến hết Chủ nhật ngày 03/01/2027.")
    body += item(b("Đi làm lại:") + " thứ Hai ngày 04/01/2027.")
    body += item(b("Phân công trực") + " theo bảng dưới đây:") + "</text:list>"
    body += '<table:table table:name="duty" table:style-name="T">' + "".join(f'<table:table-column table:style-name="{n}"/>' for n in "abc")
    body += row(cell("STT", "H", "C"), cell(b("Họ và tên"), "H", "C"), cell(b("Ngày trực"), "H", "C"))
    for n, (name, day) in enumerate(zip((x[0] for x in PEOPLE), ("01/01", "02/01", "03/01")), 1):
        body += row(cell(n, para="C"), cell(name), cell(day + "/2027", para="C"))
    body += "</table:table>"
    body += p("Người trực bảo đảm an toàn điện, nước, phòng cháy chữa cháy và báo cáo ngay khi có sự việc bất thường. Đề nghị các phòng, ban phổ biến thông báo này đến từng nhân viên.", "A")
    body += '<table:table table:name="sign" table:style-name="T"><table:table-column table:style-name="half" table:number-columns-repeated="2"/>'
    body += row(
        plain(p(b(i("Nơi nhận:"))) + p("- Như trên;") + p("- Lưu: HC.")),
        plain(p(b("TRƯỞNG PHÒNG"), "C") + p(i("(Đã ký)"), "C") + p("", "C") + p(b("Lê Văn Minh"), "C")),
    )
    body += "</table:table></office:text>"
    return m.document("text", styles, auto, master, body)


def pay():
    styles = m.style("Default", "table-cell", m.tp(style__font_name="Arial", fo__font_family="Arial", fo__font_size="10pt"))
    styles += m.style("Good", "table-cell", '<style:table-cell-properties fo:background-color="#d9ead3"/>', "Default")
    auto = '<number:number-style style:name="N"><number:number number:decimal-places="0" number:min-integer-digits="1" number:grouping="true"/></number:number-style>'
    edge = 'fo:border="0.02cm solid #8c9bab"'
    middle = 'style:vertical-align="middle"'
    look = lambda name, cells, para="", text="", data="": (
        f'<style:style style:name="{name}" style:family="table-cell" style:parent-style-name="Default"{data}>'
        f"<style:table-cell-properties {cells}/>{para}{text}</style:style>"
    )
    centre = m.pp(fo__text_align="center")
    auto += look("title", middle, centre, m.tp(fo__font_size="16pt", fo__font_weight="bold", fo__color=BLUE))
    auto += look("sub", middle, centre, m.tp(fo__font_style="italic"))
    auto += look("head", f'{edge} {middle} fo:background-color="{BLUE}" fo:wrap-option="wrap"', centre, m.tp(fo__color="#ffffff", fo__font_weight="bold"))
    auto += look("text", f"{edge} {middle}")
    auto += look("mid", f"{edge} {middle}", centre)
    auto += look("num", f"{edge} {middle}", data=' style:data-style-name="N"')
    auto += look("sum", f'{edge} {middle} fo:background-color="#dce6f2"', text=m.tp(fo__font_weight="bold"), data=' style:data-style-name="N"')
    for n, w in (("a", "1.1cm"), ("b", "4.6cm"), ("c", "2.6cm"), ("d", "1.8cm"), ("e", "3cm")):
        auto += m.style(n, "table-column", f'<style:table-column-properties style:column-width="{w}"/>')
    auto += m.style("tall", "table-row", '<style:table-row-properties style:row-height="0.95cm"/>')
    auto += m.style("row", "table-row", '<style:table-row-properties style:row-height="0.65cm"/>')
    auto += '<style:page-layout style:name="P"><style:page-layout-properties fo:page-width="29.7cm" fo:page-height="21cm" style:print-orientation="landscape" fo:margin="1.5cm" style:table-centering="horizontal" style:scale-to-X="1" style:scale-to-Y="1"/></style:page-layout>'
    auto += '<style:style style:name="ta" style:family="table" style:master-page-name="Default"><style:table-properties/></style:style>'
    master = '<style:master-page style:name="Default" style:page-layout-name="P"/>'

    def cell(v="", s="text", formula="", across=1):
        f = ' table:formula="of:=' + formula + '"' if formula else ""
        kind = ""
        if isinstance(v, (int, float)):
            kind = f' office:value-type="float" office:value="{v}"'
        elif v:
            kind = ' office:value-type="string"'
        span = f' table:number-columns-spanned="{across}" table:number-rows-spanned="1"' if across > 1 else ""
        rest = f'<table:covered-table-cell table:number-columns-repeated="{across - 1}"/>' if across > 1 else ""
        return f'<table:table-cell table:style-name="{s}"{kind}{f}{span}><text:p>{v}</text:p></table:table-cell>{rest}'

    row = lambda cells, s="row": f'<table:table-row table:style-name="{s}">' + "".join(cells) + "</table:table-row>"
    sheet = '<table:table table:name="Luong" table:style-name="ta">' + "".join(
        f'<table:table-column table:style-name="{n}"/>' for n in "abccdccc"
    )
    sheet += row([cell("BẢNG LƯƠNG THÁNG 12 NĂM 2026", "title", across=8)], "tall")
    sheet += row([cell("Công ty TNHH Ví Dụ · đơn vị tính: đồng", "sub", across=8)])
    sheet += row([cell(h, "head") for h in ("STT", "Họ và tên", "Bộ phận", "Lương cơ bản", "Ngày công", "Thưởng", "Thực lĩnh", "Ký nhận")], "tall")
    first = 4
    for i, (name, team, days, base, bonus) in enumerate(PEOPLE):
        r = first + i
        total = base * days // 26 + bonus
        sheet += row([cell(i + 1, "mid"), cell(name), cell(team), cell(base, "num"), cell(days, "mid"), cell(bonus, "num"),
                      cell(total, "num", f"[.D{r}]*[.E{r}]/26+[.F{r}]"), cell()])
    last = first + len(PEOPLE) - 1
    totals = [sum(x[3] for x in PEOPLE), sum(x[4] for x in PEOPLE), sum(x[3] * x[2] // 26 + x[4] for x in PEOPLE)]
    sheet += row([cell("Tổng cộng", "sum", across=3), cell(totals[0], "sum", f"SUM([.D{first}:.D{last}])"), cell("", "sum"),
                  cell(totals[1], "sum", f"SUM([.F{first}:.F{last}])"), cell(totals[2], "sum", f"SUM([.G{first}:.G{last}])"), cell("", "sum")])
    sheet += "<calcext:conditional-formats>"
    bar = '<calcext:data-bar calcext:positive-color="#9fc5e8" calcext:negative-color="#ff0000"><calcext:formatting-entry calcext:value="0" calcext:type="auto-minimum"/><calcext:formatting-entry calcext:value="0" calcext:type="auto-maximum"/></calcext:data-bar>'
    sheet += f'<calcext:conditional-format calcext:target-range-address="Luong.F{first}:Luong.F{last}">{bar}</calcext:conditional-format>'
    sheet += f'<calcext:conditional-format calcext:target-range-address="Luong.E{first}:Luong.E{last}"><calcext:condition calcext:apply-style-name="Good" calcext:value="&gt;=26" calcext:base-cell-address="Luong.E{first}"/></calcext:conditional-format>'
    sheet += "</calcext:conditional-formats></table:table>"
    return m.document("spreadsheet", styles, auto, master, "<office:spreadsheet>" + sheet + "</office:spreadsheet>")


def deck():
    styles = '<draw:gradient draw:name="Night" draw:style="linear" draw:start-color="#1f4e79" draw:end-color="#2e75b6" draw:angle="900"/>'
    styles += '<draw:gradient draw:name="Pale" draw:style="linear" draw:start-color="#eaf1f8" draw:end-color="#eaf1f8"/>'
    auto = m.style("dp", "drawing-page", "<style:drawing-page-properties/>")
    auto += m.style("band", "graphic", m.gp(draw__fill="gradient", draw__fill_gradient_name="Night", draw__stroke="none"))
    auto += m.style("clear", "graphic", m.gp(draw__fill="none", draw__stroke="none"))
    auto += m.style("card", "graphic", m.gp(draw__fill="gradient", draw__fill_gradient_name="Pale", draw__stroke="none", draw__textarea_vertical_align="middle"))
    auto += m.style("C", "paragraph", m.pp(fo__text_align="center"))
    auto += m.style("H", "text", m.tp(fo__font_size="32pt", fo__font_weight="bold", fo__color="#ffffff", fo__font_family="Arial"))
    auto += m.style("Big", "text", m.tp(fo__font_size="30pt", fo__font_weight="bold", fo__color=BLUE, fo__font_family="Arial"))
    auto += m.style("Small", "text", m.tp(fo__font_size="14pt", fo__color="#44546a", fo__font_family="Arial"))
    auto += '<style:page-layout style:name="S"><style:page-layout-properties fo:page-width="28cm" fo:page-height="15.75cm" style:print-orientation="landscape"/></style:page-layout>'
    master = '<style:master-page style:name="Default" style:page-layout-name="S" draw:style-name="dp"/>'
    span = lambda s, words: f'<text:p text:style-name="C"><text:span text:style-name="{s}">{words}</text:span></text:p>'
    body = '<office:presentation><draw:page draw:name="p1" draw:style-name="dp" draw:master-page-name="Default">'
    body += '<draw:rect draw:style-name="band" svg:width="28cm" svg:height="3cm" svg:x="0cm" svg:y="0cm"/>'
    body += f'<draw:frame draw:style-name="clear" svg:width="25cm" svg:height="2cm" svg:x="1.5cm" svg:y="0.6cm"><draw:text-box>{span("H", "Kết quả kinh doanh năm 2026")}</draw:text-box></draw:frame>'
    body += bars(16, 11, 1, 3.8, "Doanh thu và chi phí (triệu đồng)", 12)
    for n, (big, small) in enumerate((("2.063", "triệu đồng doanh thu"), ("+31%", "quý 4 so với quý 1"), ("10", "nhân viên"))):
        y = 4.2 + n * 3.5
        body += f'<draw:rect draw:style-name="card" svg:width="8.5cm" svg:height="3cm" svg:x="18cm" svg:y="{y}cm">{span("Big", big)}{span("Small", small)}</draw:rect>'
    body += "</draw:page></office:presentation>"
    return m.document("presentation", styles, auto, master, body)


def main():
    with tempfile.TemporaryDirectory() as tmp:
        tmp = pathlib.Path(tmp)
        for name, text, to in (("thong-bao.fodt", notice(), "doc"), ("bang-diem.fods", pay(), "xlsx"), ("trinh-chieu.fodp", deck(), "pptx")):
            source = tmp / name.replace("bang-diem", "bang-luong")
            source.write_text(text, encoding="utf-8")
            m.HERE = HERE
            m.convert(source, to, tmp / "profile")


if __name__ == "__main__":
    main()
