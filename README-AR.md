<div align="center">

<img src="docs/img/logo.svg" alt="RosPanel" width="120" height="120">

# RosPanel Extended

**لوحة ذاتية الاستضافة لإدارة VPN عبر Xray-core على خادم واحد أو شبكة من العقد.**

![Release](https://img.shields.io/github/v/release/WildSpy/rospanel-extended?sort=semver&color=2ea44f)
![Go](https://img.shields.io/github/go-mod/go-version/WildSpy/rospanel-extended)
![Linux](https://img.shields.io/badge/platform-Linux-555?logo=linux&logoColor=white)

[Русский](README.md) · [简体中文](README-ZH.md) · **العربية** · [فارسی](README-FA.md)

[التثبيت](#التثبيت) · [الانتقال من إصدارات أخرى](#الانتقال-من-إصدارات-أخرى) · [التحديث](#التحديث) · [العقد](#العقد) · [مراقبة الشبكة](#مراقبة-الشبكة) · [نقل الخادم الرئيسي](#نقل-الخادم-الرئيسي) · [الميزات](#الميزات) · [CLI](#cli) · [التطوير](#التطوير)

</div>

<div dir="rtl">

يجمع RosPanel Extended واجهة الويب وواجهة API في ملف تنفيذي واحد. يحفظ الخادم الرئيسي البيانات في SQLite ويدير [Xray-core](https://github.com/XTLS/Xray-core) والمستخدمين والاشتراكات والباقات. يحتاج المستخدم إلى تطبيق VPN منفصل.

يمكن للوحة طلب شهادات TLS تلقائيًا عبر ACME، بما في ذلك شهادات عناوين IP إذا دعمتها جهة الإصدار. استخدم اسم نطاق من البداية إذا كنت تخطط لنقل الخادم الرئيسي مع الاحتفاظ بروابط الاشتراك.

## التثبيت

### Linux + systemd

لتثبيت أحدث إصدار مستقر على Linux بمعمارية amd64 أو arm64، شغّل الأمر التالي. أدخل النطاق عند الطلب أو اترك الحقل فارغًا لاستخدام عنوان IP. يمكنك تحديد النطاق مسبقًا عبر `ROSPANEL_HOST`.

<div dir="ltr">

```bash
curl -fsSL https://raw.githubusercontent.com/WildSpy/rospanel-extended/main/install.sh | sudo bash
```

</div>

للتثبيت اليدوي استخدم الأوامر التالية. على ARM64 استبدل `amd64` بـ `arm64`.

<div dir="ltr">

```bash
curl -fsSL -o rospanel https://github.com/WildSpy/rospanel-extended/releases/latest/download/rospanel-linux-amd64
chmod +x rospanel
sudo ./rospanel install
sudo journalctl -u rospanel | grep -A6 FIRST-RUN
```

</div>

عند التثبيت لأول مرة افتح العنوان الظاهر في السجل بالمسار `/rospanel/`. اسم المستخدم وكلمة المرور هما `admin`. غيّر كلمة المرور فورًا واحفظ العنوان الكامل إذا غيّرت مسار الدخول.

### Docker

<div dir="ltr">

```bash
docker run -d --name rospanel --restart unless-stopped \
  --network host \
  --cap-add NET_ADMIN \
  --device /dev/net/tun \
  -v rospanel-data:/data \
  ghcr.io/wildspy/rospanel-extended:latest
```

</div>

يحفظ Docker البيانات في وحدة التخزين `rospanel-data`. يتطلب AmneziaWG صلاحية `NET_ADMIN` والوصول إلى `/dev/net/tun`. اعرض عنوان الدخول الأول بالأمر `docker logs rospanel`.

### الانتقال من إصدارات أخرى

عند الانتقال من AppsGanin/rospanel حدّث الخادم الرئيسي أولًا ثم العقد. لكل فرع ترقيم مستقل للإصدارات، لذا اختبر التوافق على نسخة من قاعدة البيانات. نفّذ الأمرين التاليين على الخادم الرئيسي لإنشاء نسخة احتياطية وتثبيت هذا الإصدار.

<div dir="ltr">

```bash
sudo rospanel backup /root/rospanel-before-fork.tar.gz
curl -fsSL https://raw.githubusercontent.com/WildSpy/rospanel-extended/main/install.sh | sudo bash
```

</div>

اترك حقل النطاق فارغًا للاحتفاظ بالنطاق الحالي. تبقى بيانات الدخول السابقة سارية وقد تظهر رسالة `first-run credentials not captured`. راجع `rospanel status` و`journalctl -u rospanel -n 50` وتحقق من نجاح ترحيل البيانات وتسجيل الدخول والمستخدمين والاشتراكات. للرجوع إلى الإصدار السابق استعد النسخة الاحتياطية التي أنشأتها قبل الانتقال.

إذا كان وكيل العقدة يتلقى تحديثاته من مستودع آخر، نفّذ الأمر التالي مرة واحدة على كل عقدة تستخدم systemd. لعقد Docker أعد إنشاء الحاوية بصورة هذا المشروع مع الاحتفاظ بوحدة التخزين.

<div dir="ltr">

```bash
curl -fsSL https://raw.githubusercontent.com/WildSpy/rospanel-extended/main/install.sh | sudo bash -s -- --update-node
```

</div>

يتحقق البرنامج من الملف باستخدام `SHA256SUMS` ويحفظ الملف التنفيذي القديم ثم يعيد تشغيل `rospanel-node`. تبقى العقدة مرتبطة بالخادم الرئيسي. للعودة إلى الوكيل السابق نفّذ الأمر التالي.

<div dir="ltr">

```bash
sudo mv -f /usr/local/bin/rospanel.prev /usr/local/bin/rospanel && sudo systemctl restart rospanel-node
```

</div>

## التحديث

أنشئ نسخة احتياطية وراجع [ملاحظات الإصدار](https://github.com/WildSpy/rospanel-extended/releases/latest). حدّث الخادم الرئيسي ثم الوكلاء من صفحة **الخوادم**. يعيد الوكيل المحاولة تلقائيًا إذا قيّد GitHub الطلبات. تحقق من الإصدارات والاتصال والاشتراكات. في Docker اسحب الصورة الجديدة وأعد إنشاء الحاوية بنفس وحدة التخزين.

القناة المستقرة هي الافتراضية. يمكن تفعيل إصدارات `dev` التجريبية للخادم الرئيسي والوكلاء المتوافقين من الإعدادات العامة. عند العودة للقناة المستقرة يبقى الإصدار الحالي حتى يتوفر إصدار أحدث. تُضبط جدولة التحديثات بشكل مستقل.

## العقد

افتح **الخوادم ← إضافة عقدة** وشغّل الأمر المعروض على الخادم الجديد أو ثبّت الوكيل عبر SSH. رمز الانضمام صالح لمرة واحدة خلال 24 ساعة. استخدم `--insecure` مع خادم رئيسي موثوق فقط. تتصل العقدة بالخادم الرئيسي لجلب الإعدادات والمستخدمين، ويتصل العملاء بالعقدة مباشرة. افحص الوكيل محليًا عبر `rospanel node status`. للتوجيه عبر عدة خوادم راجع [تعدد القفزات](docs/MULTIHOP.md).

### مراقبة الشبكة

- تعرض صفحة **الخوادم** جودة الاتصال. افتح مراقبة العقدة لمراجعة الرسوم البيانية والقياسات السابقة.
- **القناة** تعرض متوسط سرعتي الاستقبال والإرسال خلال دقيقة. إذا حددت سعة القناة، تحسب اللوحة نسبة الاستخدام بناءً على السرعة الأعلى بين الاتجاهين.
- **زمن الاستجابة** يُقاس عبر ICMP في الوضع التلقائي، وعند تعذره يظهر الوقت اللازم لإنشاء اتصال TCP.
- **فقدان الحزم** يُقاس عبر ICMP فقط. تعني الشرطة غياب القياسات. تعرض بطاقة الخادم الرئيسي متوسط زمن الاستجابة وفقدان الحزم.
- **صحة الخادم** درجة من 0 إلى 100.
- يمكن اختيار طريقة القياس والفاصل الزمني وتفعيل الفحوص بين العقد والإعداد التلقائي لـ ICMP على الخادم الرئيسي. يستمر جمع إحصاءات القناة عند تعطيل الفحوص.

## نقل الخادم الرئيسي

يتطلب النقل نطاقًا عامًا. أنشئ نسخة احتياطية مستقلة، ثم افتح نقل الخادم الرئيسي من قسم الإدارة وأدخل عنوان الخادم الجديد واختر طريقة تحديث DNS. شغّل الأمر الذي تولده اللوحة على الخادم الجديد خلال 15 دقيقة من إصدار رمز الاقتران.

افحص المنافذ والشهادة والبروتوكولات. عند إدارة DNS يدويًا حدّث سجلّي A وAAAA بعد التحويل. تحقق من الاشتراكات والعملاء والعقد عبر النطاق السابق وانتظر انتهاء صلاحية ذاكرة DNS المؤقتة قبل إيقاف الخادم القديم. قد تفقد بيانات إذا أعدت توجيه DNS بعد بدء الكتابة على الخادم الجديد. راجع [دليل النقل والاستعادة](docs/MIGRATION.md).

## الميزات

- **الاتصالات** تشمل VLESS Vision وXHTTP وNaiveProxy وMieru وSnell v5/v6 وHysteria2 وAmneziaWG ووكلاء Telegram وإعدادات مخصصة للاتصالات الواردة.
- **المستخدمون** يمكن تنظيمهم في مجموعات وتحديد مدة الاشتراك وحجم البيانات والسرعة والأجهزة وعناوين IP وربط الأجهزة عبر HWID. تعرض بطاقة المستخدم التطبيقات ونشاط البروتوكولات.
- **الاشتراكات** تُخصّص حسب الباقة والتطبيق مع اختيار الخوادم وتغيير الرموز وتخصيص الصفحة واستيراد اشتراكات خارجية مثل Happ Subscription.
- **الاختيار التلقائي** يعتمد على قياس التطبيق لزمن الاستجابة داخل المجموعة. يحصل Clash وsing-box على المجموعات ضمن ملف الإعدادات. في Shadowrocket أضف الاشتراك ثم استورد رابط الإعدادات من صفحة الاشتراك في قسم **Config**.

### إعدادات الاتصال

تدعم الاتصالات الواردة المخصصة أيضًا Trojan وShadowsocks-2022 وTURN-VK وWireGuard. يمكنك اختيار تصميم موقع التمويه من القوالب المدمجة (12 قالبًا).

- يُعطّل NaiveProxy وMieru افتراضيًا. يشارك الأول منفذ TLS مع VLESS ويتطلب شهادة موثوقة، ويستخدم الثاني منفذًا مستقلًا.
- يخصص Snell منفذ TCP لكل مستخدم ويستخدم UUID مفتاحًا. يدعم Shadowrocket روابط `snell://`. تتطلب ملفات Clash نواة mihomo بإصدار 1.19.26 أو أحدث لـ v5 و1.19.34 أو أحدث لـ v6.
- يدعم Telegram وكيل MTProto مع fake TLS على منفذ مستقل ووكيل WEB عبر WebSocket على منفذ TCP 443. يتطلب WEB نطاقًا خاصًا وشهادة موثوقة. يبقى منفذ fake TLS مغلقًا في وضع WEB فقط. الروابط متاحة في صفحة الاشتراك.
- يدعم [VLESS → Tor](docs/TOR.md) بروتوكول TCP فقط. اختر مجموعة مخصصة لـ Tor إذا كان المرور عبره إلزاميًا، فقد تختار المجموعة المختلطة مخرجًا عاديًا.

### الإدارة والتكامل

- التوجيه عبر WARP وOpera ومجموعات الوكلاء مع فحص التوفر.
- الباقات وحزم البيانات والمحفظة ورموز الخصم والإحالات وYooMoney وTelegram Stars.
- الأدوار والمصادقة الثنائية عبر TOTP وسجل التدقيق وكشف إساءة الاستخدام والنسخ الاحتياطي.
- بوت Telegram وتطبيق مصغر وإشعارات و[HTTP API](docs/api/ar.md) و[OpenAPI](docs/openapi.json) وWebhooks وMCP وPrometheus و[Grafana](docs/grafana/README-ar.md).
- تتوفر الواجهة بالروسية والإنجليزية والصينية والعربية والفارسية.

## CLI

- `rospanel install` — تثبيت الخدمة وتشغيلها
- `rospanel uninstall [-y]` — إزالة الخدمة مع حفظ البيانات
- `rospanel backup [FILE]` — إنشاء نسخة احتياطية
- `rospanel restore [-y] <FILE>` — استعادة نسخة احتياطية
- `rospanel disaster-recover --from <FILE> [--passphrase <PASSWORD>]` — استعادة الخادم الرئيسي بعد عطل جسيم
- `rospanel node install --join '<URL>'` — ضم عقدة
- `rospanel node status` — فحص حالة العقدة المحلية
- `rospanel node set-panel <URL>` — تغيير عنوان الخادم الرئيسي
- `rospanel node uninstall [-y]` — إزالة خدمة العقدة

تتطلب إدارة الخدمة صلاحيات root. أعد تشغيل الخدمة بعد الاستعادة. اعرض الخيارات باستخدام `rospanel help`.

## التطوير

استخدم إصدار Go المحدد في [go.mod](go.mod) مع Node.js 24.22.1 وnpm. نفّذ الأوامر من جذر المستودع. ابنِ الواجهة أولًا ليضمّن Go محتويات `web/dist` في الملف التنفيذي.

<div dir="ltr">

```bash
npm --prefix web ci
npm --prefix web run typecheck
npm --prefix web run lint
npm --prefix web run build
go test ./...
```

</div>

قبل نشر إصدار تجريبي أو مستقر شغّل [الفحص الكامل](scripts/release-preflight.sh) على نسخة نظيفة من الإصدار المرشح. استبدل 5.22.0 بوسم صورة الإصدار المستقر السابق لهذا المشروع. يلزم Docker مع دعم Linux ARM64 وAMD64 والوصول إلى `/dev/net/tun`.

<div dir="ltr">

```bash
BASELINE_VERSION=5.22.0
BASELINE_IMAGE="ghcr.io/wildspy/rospanel-extended:$BASELINE_VERSION" bash scripts/release-preflight.sh
```

</div>

يفحص البرنامج الواجهة وشيفرة Go ويشغّل [اختبارات التكامل](scripts/integration-lab.sh) ويتحقق من التثبيت الجديد والترقية على المعماريتين. راجع [سجل التغييرات](CHANGELOG.md) و[قواعد رسائل الالتزام](.agents/rules/changelog-and-commits.md).

## إخلاء المسؤولية

استخدم البرنامج على خوادمك وفق القوانين المحلية وشروط مزود الخدمة واحمِ بيانات المستخدمين. يُقدّم البرنامج دون ضمانات.

## شكر وتقدير

يعتمد المشروع على [AppsGanin/rospanel](https://github.com/AppsGanin/rospanel) و[Shu1t3/rospanel-shu1t3](https://github.com/Shu1t3/rospanel-shu1t3). نشكر مطوري Xray-core وسائر المكونات مفتوحة المصدر.

## الترخيص

[GNU AGPL v3.0](LICENSE)

</div>
