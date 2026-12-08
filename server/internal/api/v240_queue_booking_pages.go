package api

import (
	"fmt"
	"html"
	"net/url"

	"github.com/whysignage/whysignage-core/server/internal/db"
)

var bookingPublicI18n = map[string]map[string]string{
	"it": {
		"title": "Prenota il tuo appuntamento", "disabled": "Le prenotazioni online sono momentaneamente sospese.",
		"step_service": "1. Scegli il servizio", "step_date": "2. Scegli il giorno", "step_slot_window": "3. Scegli la fascia oraria",
		"step_slot_exact": "3. Scegli l'orario preciso", "step_details": "4. I tuoi dati",
		"name": "Nome e Cognome *", "email": "Email", "phone": "Telefono", "notes": "Note (opzionale)",
		"confirm_btn": "Conferma Prenotazione", "confirmed_title": "Prenotazione Confermata",
		"ref_code": "Codice Prenotazione", "qr_hint": "Mostra questo QR Code al totem o all'operatore al tuo arrivo",
		"manage_link": "Gestisci / Check-in / Annulla", "left": "disponibili", "closed_day": "Chiuso",
		"checkin_btn": "Effettua Check-in in Coda", "cancel_btn": "Annulla Prenotazione", "ticket_issued": "Ticket emesso in coda",
		"status_confirmed": "Confermato", "status_checked_in": "Check-in effettuato", "status_cancelled": "Annullato",
	},
	"en": {
		"title": "Book your appointment", "disabled": "Online booking is currently disabled.",
		"step_service": "1. Choose service", "step_date": "2. Choose day", "step_slot_window": "3. Choose time window",
		"step_slot_exact": "3. Choose exact time", "step_details": "4. Your details",
		"name": "Full Name *", "email": "Email", "phone": "Phone", "notes": "Notes (optional)",
		"confirm_btn": "Confirm Booking", "confirmed_title": "Booking Confirmed",
		"ref_code": "Booking Reference", "qr_hint": "Show this QR code upon arrival for express queue check-in",
		"manage_link": "Manage / Check-in / Cancel", "left": "left", "closed_day": "Closed",
		"checkin_btn": "Check-in to Live Queue", "cancel_btn": "Cancel Booking", "ticket_issued": "Live queue ticket issued",
		"status_confirmed": "Confirmed", "status_checked_in": "Checked In", "status_cancelled": "Cancelled",
	},
	"es": {
		"title": "Reserva tu cita", "disabled": "Las reservas en línea están desactivadas temporalmente.",
		"step_service": "1. Elige el servicio", "step_date": "2. Elige el día", "step_slot_window": "3. Elige la franja horaria",
		"step_slot_exact": "3. Elige la hora exacta", "step_details": "4. Tus datos",
		"name": "Nombre completo *", "email": "Correo electrónico", "phone": "Teléfono", "notes": "Notas",
		"confirm_btn": "Confirmar Reserva", "confirmed_title": "Reserva Confirmada",
		"ref_code": "Código de reserva", "qr_hint": "Muestra este código QR al llegar para el check-in prioritario",
		"manage_link": "Gestionar / Check-in / Cancelar", "left": "disponibles", "closed_day": "Cerrado",
		"checkin_btn": "Hacer Check-in en Fila", "cancel_btn": "Cancelar Reserva", "ticket_issued": "Ticket emitido",
		"status_confirmed": "Confirmada", "status_checked_in": "Check-in listo", "status_cancelled": "Cancelada",
	},
	"fr": {
		"title": "Réserver votre rendez-vous", "disabled": "La réservation en ligne est temporairement désactivée.",
		"step_service": "1. Choisir le service", "step_date": "2. Choisir le jour", "step_slot_window": "3. Choisir le créneau horaire",
		"step_slot_exact": "3. Choisir l'heure exacte", "step_details": "4. Vos coordonnées",
		"name": "Nom complet *", "email": "E-mail", "phone": "Téléphone", "notes": "Remarques",
		"confirm_btn": "Confirmer la réservation", "confirmed_title": "Réservation Confirmée",
		"ref_code": "Référence", "qr_hint": "Présentez ce QR code à votre arrivée",
		"manage_link": "Gérer / Check-in / Annuler", "left": "places", "closed_day": "Fermé",
		"checkin_btn": "Check-in file d'attente", "cancel_btn": "Annuler", "ticket_issued": "Ticket attribué",
		"status_confirmed": "Confirmé", "status_checked_in": "Enregistré", "status_cancelled": "Annulé",
	},
	"de": {
		"title": "Termin buchen", "disabled": "Online-Buchung ist derzeit deaktiviert.",
		"step_service": "1. Service wählen", "step_date": "2. Tag wählen", "step_slot_window": "3. Zeitfenster wählen",
		"step_slot_exact": "3. Genaue Uhrzeit wählen", "step_details": "4. Ihre Daten",
		"name": "Vollständiger Name *", "email": "E-Mail", "phone": "Telefon", "notes": "Notizen",
		"confirm_btn": "Termin bestätigen", "confirmed_title": "Buchung bestätigt",
		"ref_code": "Buchungscode", "qr_hint": "Diesen QR-Code bei Ankunft vorzeigen",
		"manage_link": "Verwalten / Check-in / Stornieren", "left": "frei", "closed_day": "Geschlossen",
		"checkin_btn": "In Warteschlange einchecken", "cancel_btn": "Buchung stornieren", "ticket_issued": "Ticket erstellt",
		"status_confirmed": "Bestätigt", "status_checked_in": "Eingecheckt", "status_cancelled": "Storniert",
	},
	"pt-PT": {
		"title": "Agendar atendimento", "disabled": "A marcação online está temporariamente desativada.",
		"step_service": "1. Escolher serviço", "step_date": "2. Escolher dia", "step_slot_window": "3. Escolher faixa horária",
		"step_slot_exact": "3. Escolher hora exata", "step_details": "4. Os seus dados",
		"name": "Nome completo *", "email": "Email", "phone": "Telefone", "notes": "Notas",
		"confirm_btn": "Confirmar Marcação", "confirmed_title": "Marcação Confirmada",
		"ref_code": "Código", "qr_hint": "Apresente este QR Code na chegada",
		"manage_link": "Gerir / Check-in / Cancelar", "left": "vagas", "closed_day": "Fechado",
		"checkin_btn": "Fazer Check-in na Fila", "cancel_btn": "Cancelar", "ticket_issued": "Senha emitida",
		"status_confirmed": "Confirmado", "status_checked_in": "Check-in efetuado", "status_cancelled": "Cancelado",
	},
	"pt-BR": {
		"title": "Agendar atendimento", "disabled": "O agendamento online está desativado no momento.",
		"step_service": "1. Escolha o serviço", "step_date": "2. Escolha o dia", "step_slot_window": "3. Escolha a faixa horária",
		"step_slot_exact": "3. Escolha o horário exato", "step_details": "4. Seus dados",
		"name": "Nome completo *", "email": "E-mail", "phone": "Telefone", "notes": "Observações",
		"confirm_btn": "Confirmar Agendamento", "confirmed_title": "Agendamento Confirmado",
		"ref_code": "Código", "qr_hint": "Apresente este QR Code ao chegar",
		"manage_link": "Gerenciar / Check-in / Cancelar", "left": "vagas", "closed_day": "Fechado",
		"checkin_btn": "Fazer Check-in na Fila", "cancel_btn": "Cancelar", "ticket_issued": "Senha emitida",
		"status_confirmed": "Confirmado", "status_checked_in": "Check-in realizado", "status_cancelled": "Cancelado",
	},
	"pl": {
		"title": "Zarezerwuj wizytę", "disabled": "Rezerwacja online jest tymczasowo wyłączona.",
		"step_service": "1. Wybierz usługę", "step_date": "2. Wybierz dzień", "step_slot_window": "3. Wybierz przedział czasowy",
		"step_slot_exact": "3. Wybierz dokładną godzinę", "step_details": "4. Twoje dane",
		"name": "Imię i nazwisko *", "email": "E-mail", "phone": "Telefon", "notes": "Uwagi",
		"confirm_btn": "Potwierdź rezerwację", "confirmed_title": "Rezerwacja potwierdzona",
		"ref_code": "Kod rezerwacji", "qr_hint": "Pokaż ten kod QR po przybyciu",
		"manage_link": "Zarządzaj / Check-in / Anuluj", "left": "wolne", "closed_day": "Zamknięte",
		"checkin_btn": "Zamelduj w kolejce", "cancel_btn": "Anuluj", "ticket_issued": "Wydano bilet",
		"status_confirmed": "Potwierdzono", "status_checked_in": "Zameldowano", "status_cancelled": "Anulowano",
	},
	"ru": {
		"title": "Онлайн-запись", "disabled": "Онлайн-запись временно отключена.",
		"step_service": "1. Выберите услугу", "step_date": "2. Выберите день", "step_slot_window": "3. Выберите интервал",
		"step_slot_exact": "3. Выберите точное время", "step_details": "4. Ваши данные",
		"name": "Имя и фамилия *", "email": "E-mail", "phone": "Телефон", "notes": "Примечания",
		"confirm_btn": "Подтвердить запись", "confirmed_title": "Запись подтверждена",
		"ref_code": "Код брони", "qr_hint": "Покажите этот QR-код по прибытии",
		"manage_link": "Управление / Check-in / Отмена", "left": "свободно", "closed_day": "Закрыто",
		"checkin_btn": "Отметиться в очереди", "cancel_btn": "Отменить", "ticket_issued": "Талон выдан",
		"status_confirmed": "Подтверждено", "status_checked_in": "Выполнена регистрация", "status_cancelled": "Отменено",
	},
	"zh": {
		"title": "预约服务时间", "disabled": "在线预约暂未开放。",
		"step_service": "1. 选择服务", "step_date": "2. 选择日期", "step_slot_window": "3. 选择时段",
		"step_slot_exact": "3. 选择精确时间", "step_details": "4. 联系信息",
		"name": "姓名 *", "email": "电子邮箱", "phone": "电话", "notes": "备注",
		"confirm_btn": "确认预约", "confirmed_title": "预约已确认",
		"ref_code": "预约编号", "qr_hint": "到达现场后请出示此二维码快速取号",
		"manage_link": "管理 / 签到 / 取消", "left": "余位", "closed_day": "休息",
		"checkin_btn": "现场签到加入队列", "cancel_btn": "取消预约", "ticket_issued": "已生成排队号",
		"status_confirmed": "已确认", "status_checked_in": "已签到", "status_cancelled": "已取消",
	},
	"hi": {
		"title": "अपॉइंटमेंट बुक करें", "disabled": "ऑनलाइन बुकिंग अस्थायी रूप से बंद है।",
		"step_service": "1. सेवा चुनें", "step_date": "2. दिन चुनें", "step_slot_window": "3. समय स्लॉट चुनें",
		"step_slot_exact": "3. सटीक समय चुनें", "step_details": "4. आपका विवरण",
		"name": "पूरा नाम *", "email": "ईमेल", "phone": "फ़ोन", "notes": "नोट्स",
		"confirm_btn": "बुकिंग की पुष्टि करें", "confirmed_title": "बुकिंग कन्फ़र्म",
		"ref_code": "बुकिंग कोड", "qr_hint": "आगमन पर प्राथमिकता चेक-इन के लिए यह QR दिखाएं",
		"manage_link": "प्रबंधित करें / चेक-इन / रद्द करें", "left": "उपलब्ध", "closed_day": "बंद",
		"checkin_btn": "कतार में चेक-इन करें", "cancel_btn": "रद्द करें", "ticket_issued": "टिकट जारी",
		"status_confirmed": "कन्फ़र्म", "status_checked_in": "चेक-इन पूर्ण", "status_cancelled": "रद्द",
	},
	"ja": {
		"title": "事前予約", "disabled": "オンライン予約は現在停止中です。",
		"step_service": "1. サービスを選択", "step_date": "2. 日付を選択", "step_slot_window": "3. 時間帯を選択",
		"step_slot_exact": "3. 時刻を選択", "step_details": "4. お客様情報",
		"name": "お名前 *", "email": "メールアドレス", "phone": "電話番号", "notes": "備考",
		"confirm_btn": "予約を確定する", "confirmed_title": "予約が確定しました",
		"ref_code": "予約番号", "qr_hint": "到着時にこのQRコードをご提示ください",
		"manage_link": "管理 / チェックイン / キャンセル", "left": "空き", "closed_day": "休業",
		"checkin_btn": "受付チェックイン", "cancel_btn": "予約キャンセル", "ticket_issued": "発券完了",
		"status_confirmed": "予約確定", "status_checked_in": "チェックイン済", "status_cancelled": "キャンセル済",
	},
	"ar": {
		"title": "احجز موعدك مسبقًا", "disabled": "الحجز عبر الإنترنت معطل حاليًا.",
		"step_service": "1. اختر الخدمة", "step_date": "2. اختر اليوم", "step_slot_window": "3. اختر الفترة الزمنية",
		"step_slot_exact": "3. اختر الوقت الدقيق", "step_details": "4. بياناتك",
		"name": "الاسم الكامل *", "email": "البريد الإلكتروني", "phone": "الهاتف", "notes": "ملاحظات",
		"confirm_btn": "تأكيد الحجز", "confirmed_title": "تم تأكيد الحجز",
		"ref_code": "رمز الحجز", "qr_hint": "أظهر رمز QR هذا عند وصولك للتسجيل السريع",
		"manage_link": "إدارة / تسجيل وصول / إلغاء", "left": "متاح", "closed_day": "مغلق",
		"checkin_btn": "تسجيل الوصول للطابور", "cancel_btn": "إلغاء الحجز", "ticket_issued": "تم إصدار التذكرة",
		"status_confirmed": "مؤكد", "status_checked_in": "تم تسجيل الوصول", "status_cancelled": "ملغى",
	},
	"he": {
		"title": "קביעת תור מראש", "disabled": "ההזמנה המקוונת מושבתת כעת.",
		"step_service": "1. בחר שירות", "step_date": "2. בחר יום", "step_slot_window": "3. בחר חלון זמן",
		"step_slot_exact": "3. בחר שעה מדויקת", "step_details": "4. פרטים אישיים",
		"name": "שם מלא *", "email": "אימייל", "phone": "טלפון", "notes": "הערות",
		"confirm_btn": "אשר הזמנה", "confirmed_title": "ההזמנה אושרה",
		"ref_code": "קוד הזמנה", "qr_hint": "הצג קוד QR זה בהגעה לצ'ק-אין מהיר",
		"manage_link": "ניהול / צ'ק-אין / ביטול", "left": "פנויים", "closed_day": "סגור",
		"checkin_btn": "בצע צ'ק-אין לתור", "cancel_btn": "בטל הזמנה", "ticket_issued": "הונפק מספר לתור",
		"status_confirmed": "מאושר", "status_checked_in": "בוצע צ'ק-אין", "status_cancelled": "בוטל",
	},
}

func bookText(loc, key string) string {
	if tbl, ok := bookingPublicI18n[loc]; ok {
		if v, exists := tbl[key]; exists {
			return v
		}
	}
	if v, exists := bookingPublicI18n["en"][key]; exists {
		return v
	}
	return key
}

func renderQueueBookingPage(loc *db.QueueLocation, cfg *db.QueueBookingConfig, services []db.QueueService, calendar []db.BookingDaySlots, locale, challenge, embedToken, parentOrigin string) string {
	dir := qrPageDir(locale)
	accent := sanitizeHexColor(loc.AccentColor, "#2563eb")
	stepSlotTitle := bookText(locale, "step_slot_window")
	if cfg.BookingMode == "exact_time" {
		stepSlotTitle = bookText(locale, "step_slot_exact")
	}

	activeServices := make([]db.QueueService, 0, len(services))
	for _, sv := range services {
		if sv.Active {
			activeServices = append(activeServices, sv)
		}
	}
	submitURL := "/api/v1/public/queue/" + url.PathEscape(loc.Slug) + "/appointments"

	disabledBanner := ""
	if !cfg.Enabled {
		disabledBanner = fmt.Sprintf(`<div class="err-box">%s</div>`, html.EscapeString(bookText(locale, "disabled")))
	}
	welcomeBlock := ""
	if cfg.WelcomeNote != "" {
		welcomeBlock = fmt.Sprintf(`<p class="sub">%s</p>`, html.EscapeString(cfg.WelcomeNote))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" dir="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s · %s</title>
<style>
*{box-sizing:border-box}
body{margin:0;min-height:100vh;background:#0a0d14;color:#f8fafc;font-family:Inter,system-ui,-apple-system,Segoe UI,Roboto,sans-serif;padding:clamp(12px,2.5vw,28px)}
.card{max-width:680px;margin:0 auto;background:#111827;border:1px solid #1f2937;border-radius:18px;padding:clamp(18px,3vw,28px)}
h1{margin:0 0 6px;font-size:1.35rem}
.sub{margin:0 0 16px;color:#94a3b8;font-size:0.9rem}
.sec{margin-bottom:18px}
.sec h2{font-size:0.9rem;color:#cbd5e1;margin:0 0 8px;font-weight:700}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(130px,1fr));gap:8px}
.chip{background:#1e293b;border:1px solid #334155;color:#f1f5f9;border-radius:10px;padding:10px;text-align:center;cursor:pointer;font-size:0.86rem;font-weight:600}
.chip.active{background:%s;border-color:%s;color:#ffffff}
.chip:disabled{opacity:0.35;cursor:not-allowed}
.chip small{display:block;font-weight:400;opacity:0.85;font-size:0.75rem;margin-top:3px}
input,textarea{width:100%%;padding:10px 12px;border-radius:10px;border:1px solid #334155;background:#0f172a;color:#f8fafc;font-size:0.95rem;margin-bottom:10px}
.btn{width:100%%;padding:12px 16px;border-radius:10px;border:0;background:%s;color:#ffffff;font-weight:700;font-size:1rem;cursor:pointer}
.btn:disabled{opacity:0.45;cursor:not-allowed}
.err-box{padding:12px;border-radius:10px;background:rgba(239,68,68,0.14);border:1px solid rgba(239,68,68,0.4);color:#fca5a5;margin-bottom:14px;font-size:0.9rem}
.ok-box{padding:18px;border-radius:12px;background:rgba(16,185,129,0.12);border:1px solid rgba(16,185,129,0.38);text-align:center}
.ref{font-family:ui-monospace,monospace;font-size:1.5rem;font-weight:800;letter-spacing:0.08em;color:#34d399;margin:8px 0}
.qr{width:170px;height:170px;background:#fff;border-radius:12px;padding:8px;margin:10px auto;display:block}
.hp-field{position:absolute;left:-9999px;width:1px;height:1px;opacity:0}
</style>
</head>
<body>
<main class="card">
  <h1>%s</h1>
  <div class="sub">%s</div>
  %s
  %s
  <div id="bk-err" class="err-box" style="display:none"></div>
  <div id="bk-form-wrap"%s>
    <div class="sec"><h2>%s</h2><div id="bk-services" class="grid"></div></div>
    <div class="sec"><h2>%s</h2><div id="bk-days" class="grid"></div></div>
    <div class="sec"><h2>%s</h2><div id="bk-slots" class="grid"></div></div>
    <form id="bk-form" class="sec">
      <h2>%s</h2>
      <input id="f-name" required placeholder="%s"/>
      <input id="f-email" type="email" %s placeholder="%s"/>
      <input id="f-phone" type="tel" %s placeholder="%s"/>
      <textarea id="f-note" rows="2" placeholder="%s"></textarea>
      <input id="f-hp" name="website_hp" class="hp-field" autocomplete="off" tabindex="-1" aria-hidden="true"/>
      <button type="submit" id="f-submit" class="btn">%s</button>
    </form>
  </div>
  <div id="bk-done" class="ok-box" style="display:none">
    <h2>%s</h2>
    <div>%s</div>
    <div id="done-ref" class="ref"></div>
    <div id="done-when" class="sub"></div>
    <img id="done-qr" class="qr" alt="Check-in QR"/>
    <p class="sub">%s</p>
    <a id="done-pass" href="#" class="btn" style="display:inline-block;text-decoration:none">%s</a>
  </div>
</main>
<script>
const SERVICES = %s;
const CALENDAR = %s;
const SUBMIT_URL = %s;
const CHALLENGE_TOKEN = %s;
const EMBED_TOKEN = %s;
const PARENT_ORIGIN = %s;
const LOCALE = %s;
const LEFT_LBL = %s;
const CLOSED_LBL = %s;

let selSvc = SERVICES[0] ? SERVICES[0].id : '';
let selDay = (CALENDAR.find(d => d.open) || {}).date || '';
let selSlot = '';

function renderServices(){
  const root = document.getElementById('bk-services');
  root.innerHTML = '';
  SERVICES.forEach(sv => {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'chip' + (sv.id === selSvc ? ' active' : '');
    btn.textContent = sv.name;
    btn.onclick = () => { selSvc = sv.id; renderServices(); };
    root.appendChild(btn);
  });
}

function renderDays(){
  const root = document.getElementById('bk-days');
  root.innerHTML = '';
  CALENDAR.forEach(day => {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'chip' + (day.date === selDay ? ' active' : '');
    btn.disabled = !day.open;
    const lbl = document.createElement('span');
    lbl.textContent = day.date;
    const sub = document.createElement('small');
    sub.textContent = day.open ? (day.slots.filter(s => s.available).length + ' slot') : (day.closed_note || CLOSED_LBL);
    btn.appendChild(lbl); btn.appendChild(sub);
    btn.onclick = () => { selDay = day.date; selSlot = ''; renderDays(); renderSlots(); };
    root.appendChild(btn);
  });
}

function renderSlots(){
  const root = document.getElementById('bk-slots');
  root.innerHTML = '';
  const day = CALENDAR.find(d => d.date === selDay);
  if(!day) return;
  day.slots.forEach(sl => {
    if(!selSlot && sl.available) selSlot = sl.start;
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'chip' + (sl.start === selSlot ? ' active' : '');
    btn.disabled = !sl.available;
    const lbl = document.createElement('span');
    lbl.textContent = sl.label;
    const sub = document.createElement('small');
    sub.textContent = sl.remaining + ' ' + LEFT_LBL;
    btn.appendChild(lbl); btn.appendChild(sub);
    btn.onclick = () => { selSlot = sl.start; renderSlots(); };
    root.appendChild(btn);
  });
}

renderServices();
renderDays();
renderSlots();

const form = document.getElementById('bk-form');
if(form){
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const errEl = document.getElementById('bk-err');
    errEl.style.display = 'none';
    const subBtn = document.getElementById('f-submit');
    subBtn.disabled = true;
    try {
      const headers = {'Content-Type': 'application/json'};
      if(EMBED_TOKEN) headers['X-WhySignage-Embed-Token'] = EMBED_TOKEN;
      const resp = await fetch(SUBMIT_URL, {
        method: 'POST',
        headers,
        body: JSON.stringify({
          service_id: selSvc,
          appointment_date: selDay,
          slot_start: selSlot,
          customer_name: document.getElementById('f-name').value,
          customer_email: document.getElementById('f-email').value,
          customer_phone: document.getElementById('f-phone').value,
          customer_note: document.getElementById('f-note').value,
          website_hp: document.getElementById('f-hp').value,
          challenge_token: CHALLENGE_TOKEN,
          locale: LOCALE
        })
      });
      const data = await resp.json();
      if(!resp.ok) throw new Error(data.error || 'Booking failed');
      document.getElementById('bk-form-wrap').style.display = 'none';
      document.getElementById('bk-done').style.display = 'block';
      document.getElementById('done-ref').textContent = data.appointment.reference_code;
      document.getElementById('done-when').textContent = data.appointment.appointment_date + ' · ' + data.appointment.slot_start + '–' + data.appointment.slot_end;
      document.getElementById('done-qr').src = data.qr_svg_url;
      document.getElementById('done-pass').href = data.pass_url;
      if(PARENT_ORIGIN && window.parent && window.parent !== window){
        window.parent.postMessage({type:'whysignage:booking_confirmed', reference_code: data.appointment.reference_code, date: data.appointment.appointment_date, slot_start: data.appointment.slot_start}, PARENT_ORIGIN);
      }
    } catch(e){
      errEl.textContent = e.message || String(e);
      errEl.style.display = 'block';
    } finally {
      subBtn.disabled = false;
    }
  });
}
</script>
</body>
</html>`,
		html.EscapeString(locale), dir,
		html.EscapeString(bookText(locale, "title")), html.EscapeString(loc.Name),
		html.EscapeString(accent), html.EscapeString(accent),
		html.EscapeString(accent),
		html.EscapeString(loc.Name),
		html.EscapeString(bookText(locale, "title")),
		welcomeBlock,
		disabledBanner,
		func() string {
			if !cfg.Enabled {
				return ` style="display:none"`
			}
			return ""
		}(),
		html.EscapeString(bookText(locale, "step_service")),
		html.EscapeString(bookText(locale, "step_date")),
		html.EscapeString(stepSlotTitle),
		html.EscapeString(bookText(locale, "step_details")),
		html.EscapeString(bookText(locale, "name")),
		func() string {
			if cfg.RequireEmail {
				return "required"
			}
			return ""
		}(),
		html.EscapeString(bookText(locale, "email")),
		func() string {
			if cfg.RequirePhone {
				return "required"
			}
			return ""
		}(),
		html.EscapeString(bookText(locale, "phone")),
		html.EscapeString(bookText(locale, "notes")),
		html.EscapeString(bookText(locale, "confirm_btn")),
		html.EscapeString(bookText(locale, "confirmed_title")),
		html.EscapeString(bookText(locale, "ref_code")),
		html.EscapeString(bookText(locale, "qr_hint")),
		html.EscapeString(bookText(locale, "manage_link")),
		safeJSONForScript(activeServices),
		safeJSONForScript(calendar),
		safeJSONForScript(submitURL),
		safeJSONForScript(challenge),
		safeJSONForScript(embedToken),
		safeJSONForScript(parentOrigin),
		safeJSONForScript(locale),
		safeJSONForScript(bookText(locale, "left")),
		safeJSONForScript(bookText(locale, "closed_day")),
	)
}

func renderQueueAppointmentPassPage(loc *db.QueueLocation, appt *db.QueueAppointment, locale string) string {
	dir := qrPageDir(locale)
	locName := ""
	slug := ""
	if loc != nil {
		locName = loc.Name
		slug = loc.Slug
	}
	qrURL := "/api/v1/public/queue-appointment/" + url.PathEscape(appt.ManageToken) + "/qr.svg"
	checkinURL := "/api/v1/public/queue-appointment/" + url.PathEscape(appt.ManageToken) + "/checkin"
	cancelURL := "/api/v1/public/queue-appointment/" + url.PathEscape(appt.ManageToken) + "/cancel"
	statusLbl := appt.Status
	switch appt.Status {
	case "confirmed":
		statusLbl = bookText(locale, "status_confirmed")
	case "checked_in":
		statusLbl = bookText(locale, "status_checked_in")
	case "cancelled":
		statusLbl = bookText(locale, "status_cancelled")
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" dir="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s · %s</title>
<style>
*{box-sizing:border-box}
body{margin:0;min-height:100vh;background:#0a0d14;color:#f8fafc;font-family:Inter,system-ui,sans-serif;padding:24px;display:flex;align-items:center;justify-content:center}
.card{width:100%%;max-width:460px;background:#111827;border:1px solid #1f2937;border-radius:18px;padding:24px;text-align:center}
.ref{font-family:ui-monospace,monospace;font-size:1.75rem;font-weight:800;color:#34d399;margin:8px 0}
.qr{width:180px;height:180px;background:#fff;border-radius:12px;padding:8px;margin:14px auto;display:block}
.btn{width:100%%;padding:12px;border-radius:10px;border:0;font-weight:700;font-size:0.95rem;cursor:pointer;margin-top:8px}
.btn-p{background:#2563eb;color:#fff}
.btn-d{background:transparent;border:1px solid #ef4444;color:#f87171}
.meta{color:#94a3b8;font-size:0.9rem;margin:6px 0}
</style>
</head>
<body>
<main class="card">
  <h1>%s</h1>
  <div class="meta">%s</div>
  <div class="ref">%s</div>
  <div class="meta">%s · %s–%s</div>
  <div class="meta" id="st-lbl">%s</div>
  <img class="qr" src="%s" alt="Check-in QR"/>
  <div id="msg" class="meta"></div>
  <button id="btn-ci" class="btn btn-p">%s</button>
  <button id="btn-ca" class="btn btn-d">%s</button>
</main>
<script>
const CHECKIN_URL = %s;
const CANCEL_URL = %s;
const JOIN_SLUG = %s;
const ISSUED_LBL = %s;
const ST = %s;

if(ST === 'checked_in' || ST === 'cancelled'){
  document.getElementById('btn-ci').style.display = 'none';
  document.getElementById('btn-ca').style.display = 'none';
}
document.getElementById('btn-ci').onclick = async () => {
  const r = await fetch(CHECKIN_URL, {method:'POST'});
  const d = await r.json();
  if(!r.ok){ document.getElementById('msg').textContent = d.error || 'Error'; return; }
  const code = d.ticket && d.ticket.ticket && d.ticket.ticket.ticket_code;
  const tok = d.ticket && d.ticket.ticket && d.ticket.ticket.public_token;
  document.getElementById('msg').textContent = ISSUED_LBL + ': ' + (code || '');
  document.getElementById('btn-ci').style.display = 'none';
  document.getElementById('btn-ca').style.display = 'none';
  if(tok && JOIN_SLUG){
    setTimeout(() => { window.location.href = '/queue/join/' + encodeURIComponent(JOIN_SLUG) + '?ticket=' + encodeURIComponent(tok); }, 1000);
  }
};
document.getElementById('btn-ca').onclick = async () => {
  const r = await fetch(CANCEL_URL, {method:'POST'});
  const d = await r.json();
  if(!r.ok){ document.getElementById('msg').textContent = d.error || 'Error'; return; }
  location.reload();
};
</script>
</body>
</html>`,
		html.EscapeString(locale), dir,
		html.EscapeString(appt.ReferenceCode), html.EscapeString(locName),
		html.EscapeString(locName),
		html.EscapeString(appt.ServiceName),
		html.EscapeString(appt.ReferenceCode),
		html.EscapeString(appt.AppointmentDate), html.EscapeString(appt.SlotStart), html.EscapeString(appt.SlotEnd),
		html.EscapeString(statusLbl),
		html.EscapeString(qrURL),
		html.EscapeString(bookText(locale, "checkin_btn")),
		html.EscapeString(bookText(locale, "cancel_btn")),
		safeJSONForScript(checkinURL),
		safeJSONForScript(cancelURL),
		safeJSONForScript(slug),
		safeJSONForScript(bookText(locale, "ticket_issued")),
		safeJSONForScript(appt.Status),
	)
}
