# topdf

[English](README.md) · **Tiếng Việt** · [Hướng dẫn đầy đủ (tiếng Anh)](docs/guide.md)

**Đổi Word, Excel, PowerPoint và OpenDocument sang PDF, không cần cài Office hay LibreOffice.** Là một chương trình chạy ngay, cũng là thư viện Go, không dùng cgo, chạy trên Linux, Windows, macOS và Android.

![topdf đổi tệp .doc, bảng tính và slide trong cửa sổ lệnh](docs/samples/demo.gif)

**Thả tệp Word, Excel, PowerPoint vào, lấy PDF ra. Không cần Office, không cần cài đặt.**

```bash
topdf don.doc don.pdf           # một tệp
topdf -d pdf *.docx *.xlsx      # cả loạt
topdf serve                     # mở http://127.0.0.1:8080 rồi tải tệp lên
```

Hai lệnh `-d` và `serve` có từ bản 0.2.0. `serve` không có mật khẩu, mặc định chỉ máy của bạn mở được.

## Làm được gì

- Đọc 10 định dạng: `.docx` `.doc` `.rtf` `.odt` · `.xlsx` `.xls` `.ods` · `.pptx` `.ppt` `.odp`. Nhận ra loại tệp theo nội dung, không theo tên.
- Không phải cài thêm gì: bộ dàn trang và font thay thế nằm sẵn bên trong.
- Tệp của người lạ: không mở gì ngoài tệp đó, không chạy macro, có giới hạn thời gian và bộ nhớ.
- Tệp gõ font cũ `.VnTime`, `VNI-Times` được đổi sang Unicode.

![Cùng một tệp .doc khi máy không có font cũ: LibreOffice ra chữ rác, topdf ra tiếng Việt](docs/samples/old-fonts.png)

## Dùng thế nào

Tải một tệp cho máy của bạn ở [trang Releases](https://github.com/itsgiahung/topdf/releases/latest), rồi:

```bash
topdf don-xin-phep.doc don-xin-phep.pdf
```

Trên Windows, tệp tải về tên `topdf-windows-amd64.exe`; mở PowerShell tại thư mục chứa nó:

```powershell
.\topdf-windows-amd64.exe don-xin-phep.doc don-xin-phep.pdf
```

Trong chương trình Go (`go get github.com/itsgiahung/topdf`):

```go
pdf, err := topdf.Convert(ctx, file) // vào []byte, ra []byte
```

## Tốt đến đâu

So với PDF do chính Microsoft Office 16 xuất ra, tỉ lệ tệp **đúng số trang**:

| Tệp | topdf | LibreOffice |
| --- | --- | --- |
| 180 `.docx` | **99%** | 97% |
| 99 `.pptx` | 100% | 100% |
| 125 `.xlsx` | **92%** | 90% |

`topdf` đã được chỉnh theo bộ tệp này, nên tệp lạ có thể kém hơn.

Tỉ lệ tệp ra **đúng số trang**, trên bộ 429 tệp thử của [office2pdf](https://github.com/developer0hye/office2pdf), lấy LibreOffice làm chuẩn:

| Tệp | topdf | office2pdf |
| --- | --- | --- |
| 185 `.docx` | **95%** | 93% |
| 139 `.xlsx` | **89%** | 81% |
| 105 `.pptx` | 100% | 100% |

Đúng số trang chưa có nghĩa là giống hệt. Slide thì LibreOffice đặt chữ và hình sát PowerPoint hơn. Số đo đầy đủ, cả chỗ còn sai: [docs/measurements.md](docs/measurements.md).

## Chưa làm được

- Nền hoa văn gạch chéo, một số đường viền đứt nét.
- Vài loại biểu đồ vành khuyên, mạng nhện, bong bóng; biểu đồ 3D.
- Bảng tính và chữ viết từ phải sang trái còn yếu hơn tệp Word.
- Muốn PDF giống Office tuyệt đối thì chỉ Office làm được.

## Tệp ra sai?

Mở một issue, kèm tệp (nhớ xoá tên và thông tin riêng) và ảnh cách Office hiển thị.

## Giấy phép

[Apache-2.0](LICENSE): dùng được cả trong phần mềm đóng, miễn giữ ghi công. Có dùng mã của người khác, nhất là [docxide-pdf](https://crates.io/crates/docxide-pdf): xem [NOTICE](NOTICE).
