package site

// Localized copy for the deterministic hub renderer.
const hubCopyJSON = `{
  "en": {
    "i18n": {
      "page.title_suffix": " — Trusted APK Download Hub",
      "page.description": "Browse curated APK download links, mirror sites and partner resources for %s. Updated regularly to keep installs fast and safe.",
      "nav.heading": "Mirror Sites",
      "side.heading": "Partner Links",
      "main.heading": "%s APK Download Hub",
      "main.subtitle": "Curated free APK resources, official mirrors and trusted partner pages.",
      "intro.heading": "About %s",
      "intro.body": "%s is an aggregated download portal that connects users to verified APK mirrors. Each link is reviewed for availability and safety. Whether you are looking for the official build, a regional mirror, or alternative installers, this hub gives you a single starting point. Bookmark this page and revisit any time the upstream source changes — the latest working URLs are always listed below.",
      "intro.cta": "Featured partners",
      "footer.note": "All trademarks belong to their respective owners. This hub only aggregates third-party links and does not host APK files directly.",
      "common.more": "More",
      "common.visit": "Visit"
    },
    "intro": [
      "Looking for {brand} APK in {year}? This page brings together verified mirror sites, regional installers and partner archives in one place. Every link below is checked for availability and is refreshed when upstream changes. New visitors can pick the closest mirror; returning users can bookmark and come back any time. We list more than {count} curated entries — start with the top section if you want the fastest route, or scroll the partner list if you prefer alternative builds.",
      "The {brand} download experience changes often: official channels rotate, mirrors come and go, and download speeds depend on your region. This {brand} hub solves that by aggregating {count}+ entry points and updating them on a rolling schedule. Whether you need the latest version, a stable older release, or a partner site that hosts a localized build, you can find it here. Each link uses standard HTTP and opens in a new tab so your browser can warn you about anything that looks off.",
      "Trustworthy {brand} APK sources are getting harder to find as the year {year} progresses. We maintain this hub specifically to make discovery painless: more than {count} carefully selected mirror sites and partner pages, each annotated and grouped. Bookmark this page if you reinstall {brand} often — the same URL will always serve the freshest curated list, even after upstream rebrands or domain migrations."
    ],
    "pack": {
      "related": [
        "{brand} Official",
        "{brand} APK",
        "{brand} Login",
        "{brand} Download",
        "{brand} Location",
        "{brand} Discussion"
      ],
      "resource_descriptions": [
        "Use this partner resource when you need a stable {brand} access point with a clear domain trail from {domain}.",
        "This mirror helps visitors compare {brand} availability, download flow and regional access without searching through unrelated pages.",
        "The listing is selected as a supporting route for {brand}, useful when the primary path is slow or unavailable."
      ],
      "article": [
        {
          "heading": "Verified access overview",
          "lead": "{brand} users usually need a page that explains where the current APK access points, mirrors and support references are collected. This resource page keeps those references in one place and highlights a stable partner route such as ",
          "tail": " so visitors can compare the active domain before opening an installer or login page."
        },
        {
          "heading": "Download and mirror context",
          "lead": "A practical APK hub should not only show a bare keyword. It should explain why a mirror exists, whether the route is intended for download, account access or regional availability. For this reason, the current {brand} snapshot includes checked resources like ",
          "tail": " together with related internal pages that describe APK, login and official access topics."
        },
        {
          "heading": "Safety notes for visitors",
          "lead": "Before using any third-party page, visitors should inspect the domain, avoid unexpected permission prompts and keep Android security settings under control. A reference such as ",
          "tail": " is shown as an external resource, while this page remains an index and does not directly host APK files."
        },
        {
          "heading": "Freshness and snapshot date",
          "lead": "This page uses the {date} external-link snapshot, which means the visible partner list stays stable for the same URL and date. If a later snapshot adds more routes, older pages keep their original pool. One selected route in this snapshot is ",
          "tail": " and the rest of the page keeps the same deterministic ordering for repeated crawls."
        },
        {
          "heading": "Related navigation",
          "lead": "For users who need more than one entry point, the related pages below separate official, APK, login and discussion intent. The external resource ",
          "tail": " is included as part of the broader {brand} discovery path, not as a forced redirect."
        }
      ],
      "faq": [
        {
          "q": "What is {brand}?",
          "a": "{brand} is presented here as an APK resource topic with related mirrors, official-style pages and partner references."
        },
        {
          "q": "Does this page host APK files directly?",
          "a": "No. This page aggregates references and external routes; it does not directly host APK files."
        },
        {
          "q": "Why do links stay stable for the same date?",
          "a": "The page uses the {date} snapshot, so repeated visits to the same URL and date keep the same external-link pool."
        },
        {
          "q": "How should visitors check a mirror?",
          "a": "Visitors should inspect the destination domain, avoid suspicious prompts and compare the route with related official or APK pages."
        }
      ]
    },
    "resource": {
      "sentences": [
        "{keyword} is listed as a neutral reference entry for visitors who want to review the destination and its update notes.",
        "The {keyword} entry keeps the destination, short summary and related navigation in one readable place.",
        "Visitors can compare the {keyword} reference with other listed resources before opening the destination."
      ],
      "paragraphs": [
        "The {keyword} entry is a local sample record. The destination domain {domain} is shown as supplied by the managed link data, while the surrounding copy stays deterministic.",
        "This {keyword} profile is generated from the local snapshot so repeated requests keep the same layout and link order.",
        "The {keyword} reference helps test link presentation, local images and multilingual page rendering without storing a downloadable file."
      ]
    },
    "sections": {
      "external": "External links",
      "article": "{brand} Resource Guide",
      "internal_nav": "Recent Link Navigation",
      "resources": "Featured External Resources",
      "related": "Related {brand} Pages",
      "faq": "FAQ"
    }
  },
  "id": {
    "i18n": {
      "page.title_suffix": " — Pusat Unduh APK Tepercaya",
      "page.description": "Kumpulan tautan unduh APK, situs mirror dan halaman mitra untuk %s. Diperbarui rutin agar instalasi tetap cepat dan aman.",
      "nav.heading": "Situs Mirror",
      "side.heading": "Tautan Mitra",
      "main.heading": "Pusat Unduh APK %s",
      "main.subtitle": "Sumber APK gratis pilihan, mirror resmi, dan halaman mitra tepercaya.",
      "intro.heading": "Tentang %s",
      "intro.body": "%s adalah portal unduh agregat yang menghubungkan pengguna ke mirror APK terverifikasi. Setiap tautan diperiksa untuk ketersediaan dan keamanan. Baik Anda mencari build resmi, mirror regional, atau penginstal alternatif, hub ini memberikan satu titik awal. Tandai halaman ini dan kunjungi kembali setiap kali sumber upstream berubah — URL terbaru yang berfungsi selalu tercantum di bawah.",
      "intro.cta": "Mitra unggulan",
      "footer.note": "Semua merek dagang adalah milik pemiliknya masing-masing. Hub ini hanya mengumpulkan tautan pihak ketiga dan tidak meng-host file APK secara langsung.",
      "common.more": "Lainnya",
      "common.visit": "Kunjungi"
    },
    "intro": [
      "Mencari {brand} APK di {year}? Halaman ini menggabungkan situs mirror terverifikasi, penginstal regional, dan arsip mitra dalam satu tempat. Setiap tautan di bawah diperiksa untuk ketersediaan dan diperbarui ketika sumber upstream berubah. Pengunjung baru dapat memilih mirror terdekat; pengguna lama dapat menandai dan kembali kapan saja. Kami mencantumkan lebih dari {count} entri pilihan — mulai dari bagian atas untuk rute tercepat, atau gulir daftar mitra jika ingin build alternatif.",
      "Pengalaman unduh {brand} sering berubah: kanal resmi berputar, mirror datang dan pergi, dan kecepatan unduh tergantung wilayah Anda. Hub {brand} ini mengatasi itu dengan menggabungkan lebih dari {count} titik masuk dan memperbaruinya secara berkala. Apakah Anda membutuhkan versi terbaru, rilis lama yang stabil, atau situs mitra yang meng-host build lokal, Anda dapat menemukannya di sini.",
      "Sumber {brand} APK yang dapat dipercaya semakin sulit ditemukan di tahun {year}. Kami merawat hub ini agar penemuan jadi mudah: lebih dari {count} situs mirror dan halaman mitra yang dipilih dengan cermat, masing-masing diberi anotasi dan dikelompokkan. Tandai halaman ini jika Anda sering memasang ulang {brand} — URL yang sama akan selalu menyajikan daftar pilihan terbaru, bahkan setelah perubahan merek atau migrasi domain di hulu."
    ],
    "pack": {
      "related": [
        "{brand} Resmi",
        "{brand} APK",
        "{brand} Masuk",
        "{brand} Unduh",
        "{brand} Lokasi",
        "{brand} Diskusi"
      ],
      "resource_descriptions": [
        "Gunakan sumber mitra ini saat membutuhkan jalur akses {brand} yang stabil dengan domain jelas dari {domain}.",
        "Mirror ini membantu pengunjung membandingkan ketersediaan {brand}, alur unduhan, dan akses regional.",
        "Daftar ini dipilih sebagai rute pendukung {brand} ketika jalur utama lambat atau tidak tersedia."
      ],
      "article": [
        {
          "heading": "Ringkasan akses terverifikasi",
          "lead": "Pengguna {brand} biasanya membutuhkan halaman yang menjelaskan titik akses APK, mirror, dan referensi bantuan terbaru. Halaman ini mengumpulkan referensi tersebut dan menampilkan rute mitra seperti ",
          "tail": " agar pengunjung dapat memeriksa domain aktif sebelum membuka halaman installer atau login."
        },
        {
          "heading": "Konteks unduhan dan mirror",
          "lead": "Hub APK yang baik tidak hanya menampilkan satu kata kunci. Halaman perlu menjelaskan apakah rute digunakan untuk unduhan, akses akun, atau ketersediaan regional. Snapshot {brand} saat ini menyertakan sumber seperti ",
          "tail": " bersama halaman internal terkait APK, masuk, dan akses resmi."
        },
        {
          "heading": "Catatan keamanan",
          "lead": "Sebelum memakai halaman pihak ketiga, pengunjung sebaiknya memeriksa domain, menghindari izin yang tidak wajar, dan menjaga pengaturan keamanan Android. Referensi seperti ",
          "tail": " ditampilkan sebagai sumber eksternal, sementara halaman ini hanya menjadi indeks."
        },
        {
          "heading": "Tanggal snapshot",
          "lead": "Halaman ini memakai snapshot tautan eksternal {date}. Artinya daftar mitra tetap stabil untuk URL dan tanggal yang sama. Salah satu rute pada snapshot ini adalah ",
          "tail": " dan urutan lainnya tetap deterministik saat dirayapi ulang."
        },
        {
          "heading": "Navigasi terkait",
          "lead": "Jika pengguna membutuhkan lebih dari satu pintu masuk, halaman terkait di bawah memisahkan maksud resmi, APK, masuk, dan diskusi. Sumber eksternal ",
          "tail": " menjadi bagian dari jalur penemuan {brand}, bukan redirect paksa."
        }
      ],
      "faq": [
        {
          "q": "Apa itu {brand}?",
          "a": "{brand} ditampilkan sebagai topik sumber APK dengan mirror, halaman resmi, dan referensi mitra terkait."
        },
        {
          "q": "Apakah halaman ini menyimpan file APK?",
          "a": "Tidak. Halaman ini mengumpulkan referensi dan rute eksternal, bukan menyimpan file APK secara langsung."
        },
        {
          "q": "Mengapa tautan stabil pada tanggal yang sama?",
          "a": "Halaman memakai snapshot {date}, sehingga URL dan tanggal yang sama tetap memakai pool tautan yang sama."
        },
        {
          "q": "Bagaimana memeriksa mirror?",
          "a": "Periksa domain tujuan, hindari permintaan izin mencurigakan, dan bandingkan dengan halaman resmi atau APK terkait."
        }
      ]
    },
    "resource": {
      "sentences": [
        "{keyword} dicatat sebagai entri referensi netral untuk memeriksa tujuan dan catatan pembaruan.",
        "Entri {keyword} menyatukan tujuan, ringkasan singkat, dan navigasi terkait dalam satu tampilan.",
        "Pengunjung dapat membandingkan referensi {keyword} dengan sumber lain sebelum membuka tujuan."
      ],
      "paragraphs": [
        "Entri {keyword} adalah data contoh lokal. Domain tujuan {domain} ditampilkan dari data tautan yang dikelola, sedangkan teks pendamping dibuat deterministik.",
        "Profil {keyword} dibuat dari snapshot lokal agar permintaan berulang mempertahankan susunan halaman dan tautan yang sama.",
        "Referensi {keyword} membantu menguji tampilan tautan, gambar lokal, dan halaman multibahasa tanpa menyimpan berkas unduhan."
      ]
    },
    "sections": {
      "external": "Tautan eksternal",
      "article": "Panduan Sumber {brand}",
      "internal_nav": "Navigasi Link Tujuh Hari",
      "resources": "Sumber Eksternal Pilihan",
      "related": "Halaman {brand} Terkait",
      "faq": "Pertanyaan Umum"
    }
  },
  "th": {
    "i18n": {
      "page.title_suffix": " — ศูนย์รวมดาวน์โหลด APK ที่เชื่อถือได้",
      "page.description": "รวมลิงก์ดาวน์โหลด APK, ไซต์มิเรอร์ และพันธมิตรของ %s อัปเดตสม่ำเสมอเพื่อการติดตั้งที่รวดเร็วและปลอดภัย",
      "nav.heading": "ไซต์มิเรอร์",
      "side.heading": "ลิงก์พันธมิตร",
      "main.heading": "ศูนย์ดาวน์โหลด APK %s",
      "main.subtitle": "แหล่งทรัพยากร APK ฟรีที่คัดสรร มิเรอร์ทางการ และหน้าพันธมิตรที่เชื่อถือได้",
      "intro.heading": "เกี่ยวกับ %s",
      "intro.body": "%s คือพอร์ทัลรวมการดาวน์โหลดที่เชื่อมผู้ใช้กับมิเรอร์ APK ที่ตรวจสอบแล้ว ลิงก์แต่ละรายการได้รับการตรวจสอบเรื่องความพร้อมใช้งานและความปลอดภัย ไม่ว่าคุณกำลังมองหาเวอร์ชันทางการ มิเรอร์ในภูมิภาค หรือผู้ติดตั้งทางเลือก ฮับนี้ให้จุดเริ่มต้นเดียว บันทึกหน้านี้และกลับมาตรวจสอบทุกครั้งที่แหล่งต้นทางเปลี่ยนแปลง URL ที่ใช้งานได้ล่าสุดจะแสดงไว้ด้านล่างเสมอ",
      "intro.cta": "พันธมิตรที่แนะนำ",
      "footer.note": "เครื่องหมายการค้าทั้งหมดเป็นของเจ้าของที่เกี่ยวข้อง ฮับนี้รวบรวมเฉพาะลิงก์ของบุคคลที่สามและไม่ได้โฮสต์ไฟล์ APK โดยตรง",
      "common.more": "เพิ่มเติม",
      "common.visit": "เข้าชม"
    },
    "intro": [
      "กำลังมองหา {brand} APK ในปี {year} อยู่หรือไม่ หน้านี้รวบรวมไซต์มิเรอร์ที่ตรวจสอบแล้ว ตัวติดตั้งระดับภูมิภาค และคลังพันธมิตรไว้ในที่เดียว ทุกลิงก์ด้านล่างถูกตรวจสอบความพร้อมใช้งานและจะรีเฟรชทุกครั้งที่แหล่งต้นทางเปลี่ยน ผู้ใช้ใหม่เลือกมิเรอร์ที่ใกล้ที่สุดได้ ผู้ใช้เดิมบันทึกหน้านี้และกลับมาเมื่อใดก็ได้ เรามีรายการที่คัดสรรกว่า {count} รายการ — เริ่มจากส่วนบนสุดเพื่อเส้นทางที่เร็วที่สุด หรือเลื่อนดูรายการพันธมิตรหากต้องการเวอร์ชันอื่น",
      "ประสบการณ์การดาวน์โหลด {brand} เปลี่ยนแปลงบ่อย ช่องทางทางการหมุนเวียน มิเรอร์มาแล้วก็ไป และความเร็วในการดาวน์โหลดขึ้นกับภูมิภาคของคุณ ฮับ {brand} นี้แก้ปัญหานั้นโดยรวบรวมจุดเริ่มต้นกว่า {count} แห่ง และอัปเดตตามตารางหมุนเวียน ไม่ว่าคุณจะต้องการเวอร์ชันล่าสุด รุ่นเก่าที่เสถียร หรือไซต์พันธมิตรที่โฮสต์เวอร์ชันแปลภาษา คุณสามารถพบได้ที่นี่",
      "แหล่ง {brand} APK ที่เชื่อถือได้หายากขึ้นเรื่อย ๆ ในปี {year} เราดูแลฮับนี้เพื่อให้การค้นหาง่ายขึ้น มีไซต์มิเรอร์และหน้าพันธมิตรที่คัดสรรอย่างพิถีพิถันกว่า {count} แห่ง แต่ละแห่งมีคำอธิบายและจัดกลุ่ม บันทึกหน้านี้หากคุณติดตั้ง {brand} ใหม่บ่อย — URL เดิมจะให้รายชื่อที่สดใหม่เสมอ แม้ต้นทางจะเปลี่ยนชื่อหรือย้ายโดเมน"
    ],
    "pack": {
      "related": [
        "{brand} ทางการ",
        "{brand} APK",
        "{brand} เข้าสู่ระบบ",
        "{brand} ดาวน์โหลด",
        "{brand} พื้นที่ให้บริการ",
        "{brand} พูดคุย"
      ],
      "resource_descriptions": [
        "ใช้แหล่งข้อมูลพาร์ทเนอร์นี้เมื่อต้องการช่องทางเข้าถึง {brand} ที่เสถียรและมีร่องรอยโดเมนชัดเจนจาก {domain}",
        "มิเรอร์นี้ช่วยให้ผู้เข้าชมเปรียบเทียบความพร้อมใช้งานของ {brand} ขั้นตอนดาวน์โหลด และการเข้าถึงตามภูมิภาคได้ง่ายขึ้น",
        "รายการนี้ถูกเลือกเป็นเส้นทางสนับสนุนของ {brand} เมื่อเส้นทางหลักช้าหรือยังไม่พร้อมใช้งาน"
      ],
      "article": [
        {
          "heading": "ภาพรวมช่องทางที่ตรวจสอบแล้ว",
          "lead": "ผู้ใช้ {brand} มักต้องการหน้าที่อธิบายว่าจุดเข้าถึง APK มิเรอร์ และแหล่งอ้างอิงสนับสนุนถูกรวบรวมไว้ที่ใด หน้านี้รวมข้อมูลเหล่านั้นไว้ในที่เดียวและแสดงเส้นทางพาร์ทเนอร์ที่เสถียร เช่น ",
          "tail": " เพื่อให้ผู้เข้าชมตรวจสอบโดเมนก่อนเปิดหน้า installer หรือเข้าสู่ระบบ"
        },
        {
          "heading": "บริบทการดาวน์โหลดและมิเรอร์",
          "lead": "ฮับ APK ที่ดีไม่ควรมีเพียงคำหลักเดียว แต่ควรอธิบายว่าเส้นทางนั้นใช้สำหรับดาวน์โหลด เข้าถึงบัญชี หรือดูความพร้อมใช้งานตามภูมิภาค Snapshot ปัจจุบันของ {brand} จึงรวมแหล่งข้อมูลที่ตรวจสอบได้ เช่น ",
          "tail": " พร้อมหน้าภายในที่เกี่ยวข้องกับ APK การเข้าสู่ระบบ และช่องทางทางการ"
        },
        {
          "heading": "ข้อควรระวังด้านความปลอดภัย",
          "lead": "ก่อนใช้หน้าภายนอก ผู้เข้าชมควรตรวจสอบโดเมน หลีกเลี่ยงคำขอสิทธิ์ที่ผิดปกติ และควบคุมการตั้งค่าความปลอดภัยของ Android แหล่งอ้างอิงอย่าง ",
          "tail": " จะแสดงเป็นทรัพยากรภายนอก ขณะที่หน้านี้ทำหน้าที่เป็นดัชนีเท่านั้น"
        },
        {
          "heading": "วันที่ Snapshot และความสดใหม่",
          "lead": "หน้านี้ใช้ snapshot ลิงก์ภายนอกวันที่ {date} ดังนั้นรายชื่อพาร์ทเนอร์ที่แสดงจะคงที่สำหรับ URL และวันที่เดียวกัน หาก snapshot ใหม่เพิ่มเส้นทางมากขึ้น หน้าเก่าจะยังเก็บ pool เดิมไว้ เส้นทางหนึ่งใน snapshot นี้คือ ",
          "tail": " และส่วนที่เหลือของหน้าจะรักษาลำดับแบบ deterministic สำหรับการ crawl ซ้ำ"
        },
        {
          "heading": "การนำทางที่เกี่ยวข้อง",
          "lead": "สำหรับผู้ใช้ที่ต้องการมากกว่าหนึ่งทางเข้า หน้าที่เกี่ยวข้องด้านล่างจะแยกเจตนาเรื่องทางการ APK เข้าสู่ระบบ และการพูดคุย ทรัพยากรภายนอก ",
          "tail": " เป็นส่วนหนึ่งของเส้นทางค้นพบ {brand} ไม่ใช่การบังคับ redirect"
        }
      ],
      "faq": [
        {
          "q": "{brand} คืออะไร?",
          "a": "{brand} ถูกนำเสนอเป็นหัวข้อทรัพยากร APK พร้อมมิเรอร์ หน้าสไตล์ทางการ และแหล่งอ้างอิงพาร์ทเนอร์ที่เกี่ยวข้อง"
        },
        {
          "q": "หน้านี้โฮสต์ไฟล์ APK โดยตรงหรือไม่?",
          "a": "ไม่ หน้านี้รวบรวมแหล่งอ้างอิงและเส้นทางภายนอก ไม่ได้โฮสต์ไฟล์ APK โดยตรง"
        },
        {
          "q": "ทำไมลิงก์จึงคงที่ในวันที่เดียวกัน?",
          "a": "หน้าใช้ snapshot วันที่ {date} ดังนั้น URL และวันที่เดียวกันจะใช้ pool ลิงก์ภายนอกชุดเดิม"
        },
        {
          "q": "ควรตรวจสอบมิเรอร์อย่างไร?",
          "a": "ควรตรวจสอบโดเมนปลายทาง หลีกเลี่ยงคำขอสิทธิ์ที่น่าสงสัย และเปรียบเทียบกับหน้าทางการหรือหน้า APK ที่เกี่ยวข้อง"
        }
      ]
    },
    "resource": {
      "sentences": [
        "{keyword} ถูกบันทึกเป็นรายการอ้างอิงกลางสำหรับตรวจสอบปลายทางและบันทึกการอัปเดต",
        "รายการ {keyword} รวมปลายทาง สรุปสั้น และการนำทางที่เกี่ยวข้องไว้ในหน้าเดียว",
        "ผู้เข้าชมสามารถเปรียบเทียบรายการ {keyword} กับแหล่งอื่นก่อนเปิดปลายทาง"
      ],
      "paragraphs": [
        "รายการ {keyword} เป็นข้อมูลตัวอย่างภายใน ชื่อโดเมนปลายทาง {domain} มาจากข้อมูลลิงก์ที่จัดการไว้ ส่วนข้อความประกอบสร้างอย่างคงที่",
        "โปรไฟล์ {keyword} สร้างจาก snapshot ภายใน เพื่อให้การเข้าชมซ้ำคงลำดับหน้าและลิงก์เดิม",
        "รายการ {keyword} ใช้ตรวจสอบการแสดงลิงก์ รูปภาพภายใน และหน้าหลายภาษา โดยไม่เก็บไฟล์ดาวน์โหลด"
      ]
    },
    "sections": {
      "external": "ลิงก์ภายนอก",
      "article": "คู่มือแหล่งข้อมูล {brand}",
      "internal_nav": "ลิงก์ภายใน 7 วันล่าสุด",
      "resources": "แหล่งข้อมูลภายนอกที่แนะนำ",
      "related": "หน้าที่เกี่ยวข้องกับ {brand}",
      "faq": "คำถามที่พบบ่อย"
    }
  },
  "vn": {
    "i18n": {
      "page.title_suffix": " - Trung tâm tải APK đáng tin cậy",
      "page.description": "Duyệt các liên kết tải APK, trang mirror và nguồn đối tác được chọn lọc cho %s. Nội dung được cập nhật định kỳ để quá trình cài đặt luôn nhanh và an toàn.",
      "nav.heading": "Trang mirror",
      "side.heading": "Liên kết đối tác",
      "main.heading": "Trung tâm tải APK %s",
      "main.subtitle": "Nguồn APK miễn phí được chọn lọc, mirror kiểu chính thức và trang đối tác đáng tin cậy.",
      "intro.heading": "Giới thiệu %s",
      "intro.body": "%s là cổng thông tin tổng hợp tải về, kết nối người dùng với các mirror APK đã được kiểm tra. Mỗi liên kết đều được xem xét về tính khả dụng và an toàn. Khi bạn cần bản chính thức, mirror theo khu vực hoặc bộ cài thay thế, hub này cung cấp một điểm bắt đầu rõ ràng.",
      "intro.cta": "Đối tác nổi bật",
      "footer.note": "Tất cả nhãn hiệu thuộc về chủ sở hữu tương ứng. Hub này chỉ tổng hợp liên kết bên thứ ba và không lưu trữ tệp APK trực tiếp.",
      "common.more": "Thêm",
      "common.visit": "Truy cập"
    },
    "intro": [
      "Bạn đang tìm APK {brand} trong năm {year}? Trang này gom các trang mirror đã kiểm tra, bộ cài theo khu vực và kho đối tác vào một nơi. Mỗi liên kết bên dưới đều được kiểm tra tính khả dụng và làm mới khi nguồn thay đổi. Người mới có thể chọn mirror gần nhất, còn người truy cập lại có thể đánh dấu trang để quay lại bất cứ lúc nào. Chúng tôi liệt kê hơn {count} mục đã chọn lọc, hãy bắt đầu từ phần đầu nếu bạn cần đường nhanh nhất.",
      "Trải nghiệm tải {brand} thay đổi thường xuyên: kênh chính thức luân chuyển, mirror có thể biến mất và tốc độ tải phụ thuộc vào khu vực. Hub {brand} này giải quyết việc đó bằng cách tổng hợp hơn {count} điểm truy cập và cập nhật theo lịch cuốn chiếu. Dù bạn cần bản mới nhất, bản cũ ổn định hay trang đối tác đã bản địa hóa, bạn đều có thể tìm thấy tại đây.",
      "Nguồn APK {brand} đáng tin cậy ngày càng khó tìm khi năm {year} tiếp diễn. Chúng tôi duy trì hub này để việc khám phá đơn giản hơn: hơn {count} mirror và trang đối tác được chọn lọc cẩn thận, mỗi mục đều được sắp xếp để dễ kiểm tra. Hãy đánh dấu trang nếu bạn thường cài lại {brand}, cùng một URL vẫn có thể phục vụ danh sách được chọn lọc mới nhất."
    ],
    "pack": {
      "related": [
        "{brand} Chính thức",
        "{brand} APK",
        "{brand} Đăng nhập",
        "{brand} Tải về",
        "{brand} Khu vực",
        "{brand} Thảo luận"
      ],
      "resource_descriptions": [
        "Dùng nguồn đối tác này khi cần một điểm truy cập {brand} ổn định với dấu vết tên miền rõ ràng từ {domain}.",
        "Mirror này giúp người truy cập so sánh tính khả dụng của {brand}, luồng tải về và khả năng truy cập theo khu vực.",
        "Danh sách này được chọn làm tuyến hỗ trợ cho {brand} khi đường dẫn chính chậm hoặc tạm thời không khả dụng."
      ],
      "article": [
        {
          "heading": "Tổng quan truy cập đã kiểm tra",
          "lead": "Người dùng {brand} thường cần một trang giải thích nơi tập hợp các điểm truy cập APK, mirror và tài liệu hỗ trợ hiện tại. Trang này giữ các tham chiếu đó ở một nơi và hiển thị một tuyến đối tác ổn định như ",
          "tail": " để khách truy cập có thể kiểm tra tên miền trước khi mở trang cài đặt hoặc đăng nhập."
        },
        {
          "heading": "Ngữ cảnh tải về và mirror",
          "lead": "Một hub APK thực tế không nên chỉ hiển thị một từ khóa. Trang cần giải thích vì sao mirror tồn tại và tuyến đó phục vụ tải về, truy cập tài khoản hay khả dụng theo khu vực. Vì vậy snapshot {brand} hiện tại gồm các nguồn đã kiểm tra như ",
          "tail": " cùng với các trang nội bộ về APK, đăng nhập và truy cập chính thức."
        },
        {
          "heading": "Ghi chú an toàn cho người truy cập",
          "lead": "Trước khi dùng bất kỳ trang bên thứ ba nào, người truy cập nên kiểm tra tên miền, tránh các yêu cầu quyền bất thường và giữ cài đặt bảo mật Android trong tầm kiểm soát. Tham chiếu như ",
          "tail": " được hiển thị như một nguồn bên ngoài, còn trang này chỉ là mục lục."
        },
        {
          "heading": "Ngày snapshot và độ mới",
          "lead": "Trang này dùng snapshot liên kết bên ngoài ngày {date}, nghĩa là danh sách đối tác hiển thị sẽ ổn định với cùng URL và cùng ngày. Nếu snapshot mới thêm nhiều tuyến hơn, các trang cũ vẫn giữ nhóm liên kết ban đầu. Một tuyến được chọn trong snapshot này là ",
          "tail": " và phần còn lại của trang giữ thứ tự cố định cho các lần thu thập lặp lại."
        },
        {
          "heading": "Điều hướng liên quan",
          "lead": "Với người dùng cần nhiều hơn một điểm truy cập, các trang liên quan bên dưới tách rõ mục đích chính thức, APK, đăng nhập và thảo luận. Nguồn bên ngoài ",
          "tail": " là một phần của hành trình khám phá {brand}, không phải chuyển hướng bắt buộc."
        }
      ],
      "faq": [
        {
          "q": "{brand} là gì?",
          "a": "{brand} được trình bày như một chủ đề tài nguyên APK với mirror, trang kiểu chính thức và tham chiếu đối tác liên quan."
        },
        {
          "q": "Trang này có lưu trữ tệp APK trực tiếp không?",
          "a": "Không. Trang này tổng hợp tham chiếu và tuyến bên ngoài, không lưu trữ tệp APK trực tiếp."
        },
        {
          "q": "Vì sao liên kết ổn định trong cùng một ngày?",
          "a": "Trang dùng snapshot {date}, nên cùng URL và cùng ngày sẽ giữ nguyên nhóm liên kết bên ngoài."
        },
        {
          "q": "Người truy cập nên kiểm tra mirror như thế nào?",
          "a": "Hãy kiểm tra tên miền đích, tránh các lời nhắc đáng ngờ và so sánh với trang chính thức hoặc trang APK liên quan."
        }
      ]
    },
    "resource": {
      "sentences": [
        "{keyword} được ghi lại như một mục tham chiếu trung lập để kiểm tra đích đến và ghi chú cập nhật.",
        "Mục {keyword} gồm đích đến, tóm tắt ngắn và điều hướng liên quan trong một bố cục dễ đọc.",
        "Người xem có thể so sánh tham chiếu {keyword} với các nguồn khác trước khi mở đích đến."
      ],
      "paragraphs": [
        "Mục {keyword} là dữ liệu mẫu cục bộ. Tên miền đích {domain} được lấy từ dữ liệu liên kết được quản lý, còn nội dung phụ được tạo ổn định.",
        "Hồ sơ {keyword} được tạo từ snapshot cục bộ để các lần truy cập lặp lại giữ nguyên thứ tự trang và liên kết.",
        "Tham chiếu {keyword} dùng để kiểm tra cách hiển thị liên kết, hình ảnh cục bộ và trang đa ngôn ngữ mà không lưu tệp tải xuống."
      ]
    },
    "sections": {
      "external": "Liên kết bên ngoài",
      "article": "Hướng dẫn tài nguyên {brand}",
      "internal_nav": "Điều hướng liên kết 7 ngày",
      "resources": "Nguồn bên ngoài nổi bật",
      "related": "Trang liên quan đến {brand}",
      "faq": "Câu hỏi thường gặp"
    }
  },
  "pt": {
    "i18n": {
      "page.title_suffix": " — Central Confiável de Referências APK",
      "page.description": "Consulte links verificados de APK, páginas espelho e portais parceiros para %s no Brasil. Conteúdo organizado para acesso móvel rápido e seguro.",
      "nav.heading": "Portais Espelho",
      "side.heading": "Links Parceiros",
      "main.heading": "Central de Acesso %s APK",
      "main.subtitle": "Recursos móveis selecionados, espelhos oficiais e páginas parceiras verificadas para Android.",
      "intro.heading": "Sobre o Portal %s",
      "intro.body": "%s reúne em um único índice os canais verificados e páginas parceiras para consulta rápida no Android. Cada referência é revisada quanto à disponibilidade e compatibilidade móvel no Brasil.",
      "intro.cta": "Parceiros em destaque",
      "footer.note": "Todas as marcas pertencem aos seus respectivos titulares. Este índice organiza apenas referências externas e não hospeda arquivos APK diretamente.",
      "common.more": "Mais",
      "common.visit": "Acessar"
    },
    "intro": [
      "Procurando referências atualizadas de {brand} APK em {year}? Esta central reúne portais espelho verificados, guias de acesso móvel e páginas parceiras em um só endereço. Listamos mais de {count} entradas selecionadas para facilitar a navegação rápida e estável em smartphones Android.",
      "Os canais de acesso para {brand} no celular exigem carregamento ágil e rotas confiáveis. Este índice de {brand} organiza {count}+ referências verificadas com estrutura consistente para que cada consulta encontre sempre os mesmos recursos técnicos e atalhos oficiais.",
      "Encontrar fontes estáveis de {brand} para Android em {year} fica mais simples com um diretório organizado. Reunimos mais de {count} páginas parceiras e referências técnicas anotadas para oferecer consulta direta e segura em qualquer região do Brasil."
    ],
    "pack": {
      "related": [
        "{brand} Oficial",
        "{brand} APK",
        "{brand} Entrar",
        "{brand} Baixar",
        "{brand} Acesso",
        "{brand} Avaliação"
      ],
      "resource_descriptions": [
        "Utilize esta referência parceira quando precisar de um ponto de acesso estável para {brand} através do domínio {domain}.",
        "Este portal auxilia na verificação de disponibilidade móvel, guia Android e acesso regional de {brand} com rapidez.",
        "Entrada selecionada como rota complementar verificada para {brand} em dispositivos móveis no Brasil."
      ],
      "article": [
        {
          "heading": "Visão geral de acesso verificado",
          "lead": "Usuários de {brand} no Android procuram referências claras que reúnam especificações móveis e canais ativos em um só lugar. Este diretório destaca rotas parceiras estáveis como ",
          "tail": " para facilitar a conferência do domínio oficial antes de iniciar a navegação no celular."
        },
        {
          "heading": "Contexto de compatibilidade e espelhos móveis",
          "lead": "Uma central Android eficiente contextualiza cada rota conforme sua finalidade de consulta, instalação ou acesso rápido. Por isso, o índice atual de {brand} inclui recursos verificados como ",
          "tail": " ao lado de guias técnicos sobre compatibilidade e desempenho no sistema Android."
        },
        {
          "heading": "Recomendações de segurança móvel",
          "lead": "Antes de abrir qualquer portal externo, confira sempre o endereço no navegador e mantenha as configurações de proteção do Android ativas. A referência ",
          "tail": " aparece identificada como recurso externo parceiro dentro deste catálogo informativo."
        },
        {
          "heading": "Consistência e organização do índice",
          "lead": "Esta página utiliza o registro estruturado de {date}, mantendo a lista de parceiros perfeitamente estável para o mesmo endereço consultado. Entre as rotas selecionadas está ",
          "tail": " preservando ordenação determinística em todas as verificações subsequentes."
        },
        {
          "heading": "Navegação complementar relacionada",
          "lead": "Para quem deseja comparar diferentes pontos de entrada, os tópicos abaixo organizam informações de versão, suporte móvel e acesso oficial. O portal externo ",
          "tail": " integra o roteiro informativo dedicado a {brand} para usuários brasileiros."
        }
      ],
      "faq": [
        {
          "q": "O que é a central {brand}?",
          "a": "{brand} é apresentado como um índice técnico de referências móveis, reunindo páginas parceiras e informações de compatibilidade Android."
        },
        {
          "q": "Esta página hospeda arquivos APK diretamente?",
          "a": "Não. Esta página funciona exclusivamente como catálogo informativo de referências externas e não armazena arquivos executáveis."
        },
        {
          "q": "Por que os links permanecem consistentes neste endereço?",
          "a": "O diretório utiliza seleção determinística vinculada ao domínio e endereço da página, garantindo estabilidade total em consultas repetidas."
        },
        {
          "q": "Como verificar uma referência externa com segurança?",
          "a": "Confira o domínio de destino exibido, utilize conexão HTTPS segura e consulte os detalhes técnicos antes de prosseguir no navegador móvel."
        }
      ]
    },
    "resource": {
      "sentences": [
        "{keyword} figura como referência técnica selecionada para consulta de disponibilidade e notas móveis no Android.",
        "O item {keyword} apresenta destino verificado, resumo objetivo e compatibilidade otimizada para telas de celular.",
        "Consulte a referência {keyword} em {domain} para conferir orientações atualizadas e acesso móvel estável."
      ],
      "paragraphs": [
        "A ficha de {keyword} em {domain} integra o catálogo gerenciado com ordenação estável e contexto em português.",
        "O perfil {keyword} mantém correspondência consistente para esta rota, facilitando auditoria técnica e navegação rápida.",
        "A referência {keyword} organiza informações de acesso móvel e compatibilidade Android sem hospedar pacotes locais."
      ]
    },
    "sections": {
      "external": "Links externos",
      "article": "Guia de recursos {brand}",
      "internal_nav": "Navegação de índice 7 dias",
      "resources": "Fontes externas em destaque",
      "related": "Páginas relacionadas a {brand}",
      "faq": "Perguntas frequentes"
    }
  }
}`
