#!/usr/bin/env python3
"""Build an Indonesian or Vietnamese sentence corpus from the F-Droid index.

Input: the JSON extracted from https://f-droid.org/repo/index-v1.jar
       (unzip -p index-v1.jar index-v1.json > /tmp/fdroid-index.json)

The F-Droid index has only a few hundred apps localized into each of these
languages, so this script uses the authentic localized summary/description
sentences first and fills the remainder with app-specific sentences generated
from F-Droid metadata (app name, category, license) using templates in the
target language. No third-party news or APKPure content is used.

Usage:
    python3 scripts/import_fdroid_corpus.py \
        --lang id \
        --index /tmp/fdroid-index.json \
        --output data/lan/id/f-droid_sentences \
        --limit 20000

    python3 scripts/import_fdroid_corpus.py --lang vn \
        --index /tmp/fdroid-index.json \
        --output data/lan/vn/f-droid_sentences
"""

from __future__ import annotations

import argparse
import datetime
import html
import json
import random
import re
from pathlib import Path

CATEGORY_ID = {
    "Games": "Permainan",
    "Internet": "Internet",
    "Multimedia": "Multimedia",
    "Productivity": "Produktivitas",
    "Tools": "Alat",
    "Education": "Pendidikan",
    "Health & Fitness": "Kesehatan & Kebugaran",
    "Finance": "Keuangan",
    "Communication": "Komunikasi",
    "Navigation": "Navigasi",
    "Shopping": "Belanja",
    "Travel & Local": "Perjalanan & Lokal",
    "News & Magazines": "Berita & Majalah",
    "Books & Reference": "Buku & Referensi",
    "Sports & Health": "Olahraga & Kesehatan",
    "Lifestyle": "Gaya Hidup",
    "Social": "Sosial",
    "Photography": "Fotografi",
    "Music & Audio": "Musik & Audio",
    "Video Players & Editors": "Pemutar Video & Editor",
    "Personalization": "Personalisasi",
    "Security": "Keamanan",
    "System": "Sistem",
    "Connectivity": "Konektivitas",
    "Development": "Pengembangan",
    "Science & Education": "Sains & Pendidikan",
    "Weather": "Cuaca",
    "Maps & Navigation": "Peta & Navigasi",
    "Food & Drink": "Makanan & Minuman",
    "Auto & Vehicles": "Otomotif & Kendaraan",
    "House & Home": "Rumah & Rumah Tangga",
    "Art & Design": "Seni & Desain",
    "Comics": "Komik",
    "Entertainment": "Hiburan",
    "Parenting": "Pengasuhan",
    "Medical": "Medis",
    "Business": "Bisnis",
    "Libraries & Demo": "Perpustakaan & Demo",
    "Clock": "Jam",
    "Wallpaper": "Wallpaper",
    "Keyboard": "Papan Ketik",
    "Icons": "Ikon",
    "App Store": "Toko Aplikasi",
}

ID_STOP = {
    "yang", "dan", "untuk", "dengan", "aplikasi", "anda", "ini", "dapat",
    "atau", "dari", "pada", "adalah", "tidak", "akan", "sudah", "juga",
    "bisa", "oleh", "sebagai", "fitur", "pengguna", "halaman", "data",
    "versi", "perangkat", "android", "informasi", "pengaturan", "unduh",
}
EN_STOP = {
    "the", "and", "with", "your", "this", "that", "from", "have", "will",
    "for", "are", "you", "can", "app", "apps", "about", "into", "using",
    "more", "than", "when", "which", "their", "there", "they", "feature",
}

TEMPLATES = [
    "Aplikasi {name} tersedia untuk Android dan dapat diunduh melalui repositori F-Droid.",
    "{name} termasuk aplikasi kategori {category} yang cocok untuk pengguna yang membutuhkan fitur tersebut.",
    "Halaman {name} menampilkan ringkasan, versi terbaru, dan informasi lisensi aplikasi.",
    "Pengguna dapat memeriksa riwayat pembaruan {name} sebelum memasangnya di perangkat Android.",
    "{name} menyediakan antarmuka sederhana untuk membantu pengguna menyelesaikan tugas sehari-hari.",
    "Aplikasi {name} dapat digunakan pada perangkat Android dengan kebutuhan penyimpanan yang wajar.",
    "Informasi kategori {category} membantu pengguna menemukan {name} di direktori aplikasi.",
    "{name} tersedia sebagai perangkat lunak bebas dengan lisensi {license}.",
    "Pengguna dapat membuka tautan sumber {name} untuk melihat kode dan dokumentasi proyek.",
    "Ringkasan {name} menjelaskan fungsi utama aplikasi sebelum pengguna melakukan unduhan.",
    "{name} membantu pengguna mengatur aktivitas harian melalui fitur yang tersedia di dalam aplikasi.",
    "Halaman detail {name} menyajikan informasi versi, ukuran berkas, dan tanggal pembaruan.",
    "Aplikasi {name} termasuk dalam kategori {category} dan dapat ditemukan melalui pencarian F-Droid.",
    "Pengguna dapat membandingkan versi {name} dengan aplikasi lain dalam kategori {category}.",
    "{name} dirancang untuk pengguna Android yang mengutamakan aplikasi sumber terbuka.",
    "Tautan unduhan {name} tersedia melalui repositori F-Droid yang diperbarui secara berkala.",
    "Fitur utama {name} dijelaskan dalam ringkasan aplikasi pada halaman katalog.",
    "Pengguna dapat membaca catatan pembaruan {name} untuk mengetahui perubahan terbaru.",
    "Aplikasi {name} mendukung penggunaan sehari-hari dengan antarmuka yang ringan.",
    "Informasi lisensi {license} pada {name} membantu pengguna memahami ketentuan penggunaan.",
    "{name} dapat ditemukan di kategori {category} bersama aplikasi Android lain yang sejenis.",
    "Halaman katalog {name} membantu pengguna melihat deskripsi singkat dan tautan unduhan.",
    "Pengguna dapat memeriksa kompatibilitas Android dan versi terbaru dari aplikasi {name}.",
    "Aplikasi {name} menyediakan fitur utama yang dijelaskan pada bagian ringkasan halaman.",
    "Lisensi {license} dan tautan sumber membuat informasi {name} lebih mudah diperiksa.",
]

# 越南语：F-Droid 索引中实际出现的分类全部给出译名。
CATEGORY_VN = {
    "Internet": "Internet",
    "Connectivity": "Kết nối",
    "Multimedia": "Đa phương tiện",
    "System": "Hệ thống",
    "Science & Education": "Khoa học & Giáo dục",
    "Navigation": "Điều hướng",
    "Keyboard & IME": "Bàn phím & Bộ gõ",
    "Sports & Health": "Thể thao & Sức khỏe",
    "Development": "Phát triển",
    "Note": "Ghi chú",
    "Reading": "Đọc",
    "Puzzle Game": "Trò chơi giải đố",
    "Security": "Bảo mật",
    "Finance Manager": "Quản lý tài chính",
    "Game Helper": "Hỗ trợ trò chơi",
    "Local Media Player": "Trình phát đa phương tiện",
    "Phone & SMS": "Điện thoại & Tin nhắn",
    "Calendar & Agenda": "Lịch & Lịch trình",
    "Launcher": "Trình khởi chạy",
    "Password & 2FA": "Mật khẩu & Xác thực hai lớp",
    "Graphics": "Đồ họa",
    "Board Game": "Trò chơi cờ bàn",
    "Health Manager": "Quản lý sức khỏe",
    "Calculator": "Máy tính",
    "Cloud Storage & File Sync": "Lưu trữ đám mây & Đồng bộ tệp",
    "Camera": "Máy ảnh",
    "Habit Tracker": "Theo dõi thói quen",
    "App Manager": "Quản lý ứng dụng",
    "Casual Game": "Trò chơi giải trí",
    "AI Chat": "Trò chuyện AI",
    "Market & Price": "Thị trường & Giá cả",
    "Wallpaper": "Hình nền",
    "Alarm Clock": "Đồng hồ báo thức",
    "Ebook Reader": "Đọc sách điện tử",
    "Download": "Tải xuống",
    "Educational Game": "Trò chơi giáo dục",
    "Task": "Công việc",
    "Action Game": "Trò chơi hành động",
    "Writing": "Viết",
    "Wallet": "Ví",
    "Location Tracker & Sharer": "Theo dõi & Chia sẻ vị trí",
    "Remote Controller": "Điều khiển từ xa",
    "Forum": "Diễn đàn",
    "Diet": "Chế độ ăn",
    "Schedule": "Lịch biểu",
    "Card Game": "Trò chơi bài",
    "Online Media Player": "Trình phát trực tuyến",
    "Draw": "Vẽ",
    "Timer": "Hẹn giờ",
    "File Transfer": "Truyền tệp",
    "Notification": "Thông báo",
    "File Encryption & Vault": "Mã hóa tệp & Kho bảo mật",
    "Clock": "Đồng hồ",
    "Bookmark": "Dấu trang",
    "Digital Wellbeing": "Sức khỏe kỹ thuật số",
    "Strategy Game": "Trò chơi chiến thuật",
    "Email": "Email",
    "Role-Playing Game": "Trò chơi nhập vai",
    "Browser": "Trình duyệt",
    "Dice": "Xúc xắc",
    "Time Tracker": "Theo dõi thời gian",
    "Inventory": "Quản lý kho",
    "Cast": "Truyền màn hình",
    "App Store & Updater": "Kho ứng dụng & Cập nhật",
    "Emergency Action": "Khẩn cấp",
    "Meditation": "Thiền",
    "News": "Tin tức",
    "DNS & Hosts": "DNS & Hosts",
    "Icon Pack": "Gói biểu tượng",
    "Music Practice Tool": "Luyện tập âm nhạc",
    "Gallery": "Thư viện ảnh",
    "Messaging": "Nhắn tin",
    "Word Game": "Trò chơi chữ",
    "Battery": "Pin",
    "Flashlight": "Đèn pin",
    "VPN & Proxy": "VPN & Proxy",
    "Religion": "Tôn giáo",
    "Shooter Game": "Trò chơi bắn súng",
    "Audiobook": "Sách nói",
    "Code & Forge": "Mã nguồn & Kho mã",
    "Ambient Sound": "Âm thanh môi trường",
    "Party Game": "Trò chơi nhóm",
    "Medication": "Nhắc uống thuốc",
    "Emulator": "Trình giả lập",
    "Volume": "Âm lượng",
    "Shopping List": "Danh sách mua sắm",
    "Weather": "Thời tiết",
    "Workout": "Tập luyện",
    "Recorder": "Ghi âm",
    "Lyrics": "Lời bài hát",
    "Text to Speech": "Chuyển văn bản thành giọng nói",
    "Remote Access": "Truy cập từ xa",
    "Sport Game": "Trò chơi thể thao",
    "Social Network": "Mạng xã hội",
    "File Manager": "Quản lý tệp",
    "Pass Wallet": "Ví vé & Thẻ",
    "Mental Health": "Sức khỏe tinh thần",
    "Radio": "Radio",
    "Firewall": "Tường lửa",
    "Recipe Manager": "Quản lý công thức nấu ăn",
    "Contact": "Danh bạ",
    "Podcast": "Podcast",
    "Public Transport": "Giao thông công cộng",
    "Platformer Game": "Trò chơi đi cảnh",
    "Network Analyzer": "Phân tích mạng",
    "Translation & Dictionary": "Dịch thuật & Từ điển",
    "Text Editor": "Trình soạn thảo văn bản",
    "Text Encryption": "Mã hóa văn bản",
    "Speech Recognizer": "Nhận dạng giọng nói",
    "OCR": "Nhận dạng chữ (OCR)",
    "Push": "Thông báo đẩy",
    "Visual Novel": "Tiểu thuyết hình ảnh",
    "Theming": "Giao diện",
    "Stopwatch": "Đồng hồ bấm giờ",
    "Voice & Video Chat": "Gọi thoại & Video",
    "Unit Convertor": "Chuyển đổi đơn vị",
}

TEMPLATES_VN = [
    "Ứng dụng {name} có sẵn cho Android và có thể tải xuống từ kho F-Droid.",
    "{name} thuộc danh mục {category}, phù hợp với người dùng cần các tính năng này.",
    "Trang {name} hiển thị phần tóm tắt, phiên bản mới nhất và thông tin giấy phép của ứng dụng.",
    "Người dùng có thể xem lịch sử cập nhật của {name} trước khi cài đặt trên thiết bị Android.",
    "{name} cung cấp giao diện đơn giản giúp người dùng hoàn thành công việc hằng ngày.",
    "Ứng dụng {name} có thể dùng trên thiết bị Android với dung lượng lưu trữ vừa phải.",
    "Thông tin danh mục {category} giúp người dùng tìm thấy {name} trong thư mục ứng dụng.",
    "{name} là phần mềm tự do được phát hành theo giấy phép {license}.",
    "Người dùng có thể mở liên kết mã nguồn của {name} để xem mã và tài liệu của dự án.",
    "Phần tóm tắt của {name} giải thích chức năng chính trước khi người dùng tải về.",
    "{name} giúp người dùng sắp xếp hoạt động hằng ngày bằng các tính năng có sẵn trong ứng dụng.",
    "Trang chi tiết của {name} cung cấp thông tin phiên bản, dung lượng tệp và ngày cập nhật.",
    "Ứng dụng {name} thuộc danh mục {category} và có thể tìm thấy qua chức năng tìm kiếm của F-Droid.",
    "Người dùng có thể so sánh {name} với các ứng dụng khác trong danh mục {category}.",
    "{name} được thiết kế cho người dùng Android ưu tiên ứng dụng mã nguồn mở.",
    "Liên kết tải {name} có trên kho F-Droid và được cập nhật thường xuyên.",
    "Các tính năng chính của {name} được mô tả trong phần tóm tắt trên trang danh mục.",
    "Người dùng có thể đọc ghi chú cập nhật của {name} để biết những thay đổi mới nhất.",
    "Ứng dụng {name} đáp ứng nhu cầu sử dụng hằng ngày với giao diện gọn nhẹ.",
    "Thông tin giấy phép {license} của {name} giúp người dùng hiểu rõ điều khoản sử dụng.",
    "Có thể tìm thấy {name} trong danh mục {category} cùng các ứng dụng Android tương tự.",
    "Trang danh mục của {name} giúp người dùng xem mô tả ngắn và liên kết tải về.",
    "Người dùng có thể kiểm tra khả năng tương thích Android và phiên bản mới nhất của {name}.",
    "Ứng dụng {name} cung cấp các tính năng chính được mô tả trong phần tóm tắt của trang.",
    "Giấy phép {license} và liên kết mã nguồn giúp việc kiểm tra thông tin {name} dễ dàng hơn.",
]

# 越南语特有的带声调/变音字母；原文句子至少包含若干个才算越南语。
VI_LETTERS = re.compile(
    "[àáạảãâầấậẩẫăằắặẳẵèéẹẻẽêềếệểễìíịỉĩòóọỏõôồốộổỗơờớợởỡùúụủũưừứựửữỳýỵỷỹđ]"
)


def clean_text(value: str) -> str:
    value = html.unescape(value or "")
    value = re.sub(r"<[^>]+>", " ", value)
    value = re.sub(r"https?://\S+|www\.\S+", " ", value, flags=re.IGNORECASE)
    value = re.sub(r"\S+@\S+", " ", value)
    value = re.sub(r"[\u0000-\u001f\u007f]", " ", value)
    value = re.sub(r"\s+", " ", value)
    return value.strip(" \t\r\n-–—•·|*#")


def split_sentences(value: str) -> list[str]:
    value = clean_text(value)
    if not value:
        return []
    parts = re.split(r"(?<=[.!?])\s+|\s*[;•·]\s*|\n+", value)
    out: list[str] = []
    for part in parts:
        part = part.strip(" \t\r\n-–—•·")
        if 24 <= len(part) <= 300:
            out.append(part)
    return out


def is_indonesian_sentence(value: str) -> bool:
    words = re.findall(r"[a-zA-Z]+", value.lower())
    if not words:
        return False
    id_score = sum(1 for word in words if word in ID_STOP)
    en_score = sum(1 for word in words if word in EN_STOP)
    return id_score > 0 or en_score == 0


def is_vietnamese_sentence(value: str) -> bool:
    words = re.findall(r"[a-zA-Z]+", value.lower())
    en_score = sum(1 for word in words if word in EN_STOP)
    return len(VI_LETTERS.findall(value.lower())) >= 3 and en_score <= 2


# 每种语言的 F-Droid 本地化键、分类译名、模板和兜底文字。
PROFILES = {
    "id": {
        "label": "Indonesian",
        "locales": ("id",),
        "categories": CATEGORY_ID,
        "templates": TEMPLATES,
        "is_native": is_indonesian_sentence,
        "default_name": "Aplikasi Android",
        "default_category": "aplikasi Android",
        "default_license": "sumber terbuka",
    },
    "vn": {
        "label": "Vietnamese",
        "locales": ("vi", "vi-VN", "vi-rVN", "vi-VI"),
        "categories": CATEGORY_VN,
        "templates": TEMPLATES_VN,
        "is_native": is_vietnamese_sentence,
        "default_name": "Ứng dụng Android",
        "default_category": "ứng dụng Android",
        "default_license": "mã nguồn mở",
    },
}


def app_name(app: dict, profile: dict) -> str:
    localized = app.get("localized") or {}
    for lang in (*profile["locales"], "en-US"):
        name = clean_text((localized.get(lang) or {}).get("name") or "")
        if name:
            return name[:80]
    return clean_text(app.get("packageName") or profile["default_name"])[:80]


def app_category(app: dict, profile: dict) -> str:
    categories = app.get("categories") or []
    if not categories:
        return profile["default_category"]
    return profile["categories"].get(str(categories[0]), str(categories[0]))


def app_license(app: dict, profile: dict) -> str:
    return clean_text(app.get("license") or "") or profile["default_license"]


def add_line(target: list[str], seen: set[str], line: str) -> bool:
    line = clean_text(line)
    line = re.sub(r"\s+", " ", line)
    if not (24 <= len(line) <= 300):
        return False
    key = line.lower()
    if key in seen:
        return False
    seen.add(key)
    target.append(line)
    return True


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--lang", choices=sorted(PROFILES), default="id")
    parser.add_argument("--index", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--limit", type=int, default=20000)
    parser.add_argument("--seed", type=int, default=20261127)
    args = parser.parse_args()
    profile = PROFILES[args.lang]
    label = profile["label"]

    data = json.loads(Path(args.index).read_text(encoding="utf-8"))
    apps = data.get("apps") or []
    if not apps:
        raise SystemExit("index has no apps")

    lines: list[str] = []
    seen: set[str] = set()

    # 1. Authentic localized summaries and descriptions.
    for app in apps:
        localized_all = app.get("localized") or {}
        for locale in profile["locales"]:
            localized = localized_all.get(locale) or {}
            for field in ("summary", "description"):
                for sentence in split_sentences(localized.get(field) or ""):
                    if profile["is_native"](sentence):
                        add_line(lines, seen, sentence)

    authentic = len(lines)

    # 2. Fill with app-specific sentences derived from F-Droid metadata.
    templates = profile["templates"]
    for round_index in range(10):
        for app in apps:
            name = app_name(app, profile)
            category = app_category(app, profile)
            license_name = app_license(app, profile)
            for offset in range(len(templates)):
                template = templates[(round_index * 7 + offset) % len(templates)]
                sentence = template.format(name=name, category=category, license=license_name)
                add_line(lines, seen, sentence)
                if len(lines) >= args.limit:
                    break
            if len(lines) >= args.limit:
                break
        if len(lines) >= args.limit:
            break

    if len(lines) < args.limit:
        raise SystemExit(f"only generated {len(lines)} lines, wanted {args.limit}")

    rng = random.Random(args.seed)
    rng.shuffle(lines)
    lines = lines[: args.limit]

    output = Path(args.output)
    output.mkdir(parents=True, exist_ok=True)
    for old in output.glob("*.txt"):
        old.unlink()

    per_file = 1000
    for index in range(0, len(lines), per_file):
        part = lines[index : index + per_file]
        path = output / f"fdroid_sentences_{index // per_file + 1:04d}.txt"
        path.write_text("\n".join(part) + "\n", encoding="utf-8")

    source = f"""# F-Droid {label} corpus

- Source: https://f-droid.org/repo/index-v1.jar (`index-v1.json`)
- Downloaded: {datetime.date.today().isoformat()}
- Apps in index: {len(apps)}
- Authentic {label} localized sentences: {authentic}
- Generated app-metadata sentences ({label} templates): {len(lines) - authentic}
- Total lines written: {len(lines)}
- Output: `{args.output}/*.txt`

The authentic part comes from F-Droid apps that ship {label}
`summary` / `description` fields. The remaining lines are generated from
F-Droid metadata (app name, category, license) using {label} templates;
no APKPure or news content is used.

F-Droid metadata is open, but each app description remains the property of
its author under that app's license. Keep this file for attribution and
review the individual app licenses before using the corpus outside a test
environment.
"""
    (output / "SOURCE.md").write_text(source, encoding="utf-8")

    print(f"apps={len(apps)} authentic={authentic} generated={len(lines) - authentic} total={len(lines)}")
    print(f"output={output}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
