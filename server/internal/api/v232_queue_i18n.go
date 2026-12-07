package api

import (
	"net/http"
	"strings"
)

type queueLocaleMeta struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	RTL   bool   `json:"rtl"`
}

var queueLocaleList = []queueLocaleMeta{
	{Code: "it", Label: "Italiano"},
	{Code: "en", Label: "English"},
	{Code: "es", Label: "Español"},
	{Code: "fr", Label: "Français"},
	{Code: "de", Label: "Deutsch"},
	{Code: "pt-PT", Label: "Português (PT)"},
	{Code: "pt-BR", Label: "Português (BR)"},
	{Code: "pl", Label: "Polski"},
	{Code: "ru", Label: "Русский"},
	{Code: "zh", Label: "中文"},
	{Code: "hi", Label: "हिन्दी"},
	{Code: "ja", Label: "日本語"},
	{Code: "ar", Label: "العربية", RTL: true},
	{Code: "he", Label: "עברית", RTL: true},
}

var queuePublicI18n = map[string]map[string]string{
	"it": {
		"join_title": "Prendi il numero", "select_service": "Scegli un servizio", "name_label": "Il tuo nome (opzionale)",
		"name_placeholder": "Es. Marco", "take_ticket": "Prendi il numero", "issuing": "Emissione in corso...",
		"waiting": "in attesa", "min_est": "min stimati", "closed_msg": "La coda è temporaneamente chiusa o in pausa.",
		"full_msg": "Coda momentaneamente al completo.", "active_banner": "Hai già un biglietto attivo:", "open_ticket": "Apri biglietto",
		"ticket_title": "Il tuo turno", "your_number": "Il tuo numero", "service": "Servizio", "counter": "Sportello",
		"ahead": "Persone davanti a te", "est_wait": "Attesa stimata", "minutes": "min", "live": "LIVE",
		"st_waiting": "In attesa", "st_called": "È il tuo turno!", "st_serving": "In servizio", "st_completed": "Completato",
		"st_no_show": "Chiamata scaduta", "st_cancelled": "Annullato",
		"called_banner": "Recati subito allo sportello", "cancel_btn": "Lascia la coda", "cancel_confirm": "Vuoi davvero annullare il tuo numero?",
		"sound_on": "Avviso sonoro attivo", "sound_enable": "Attiva avviso sonoro", "new_ticket": "Prendi un altro numero",
		"board_now": "Ora allo sportello", "board_none": "In attesa di chiamata", "board_recent": "Ultime chiamate",
		"board_services": "Situazione code", "scan_qr": "Scansiona per metterti in coda", "no_services": "Nessun servizio attivo",
		"speech_prefix": "Numero", "speech_counter": "sportello",
	},
	"en": {
		"join_title": "Take a number", "select_service": "Choose a service", "name_label": "Your name (optional)",
		"name_placeholder": "e.g. Alex", "take_ticket": "Get ticket", "issuing": "Issuing ticket...",
		"waiting": "waiting", "min_est": "min est.", "closed_msg": "Queue check-in is currently paused or closed.",
		"full_msg": "Queue capacity reached.", "active_banner": "You already have an active ticket:", "open_ticket": "Open ticket",
		"ticket_title": "Your ticket", "your_number": "Your number", "service": "Service", "counter": "Counter",
		"ahead": "People ahead of you", "est_wait": "Estimated wait", "minutes": "min", "live": "LIVE",
		"st_waiting": "Waiting", "st_called": "It's your turn!", "st_serving": "Now serving", "st_completed": "Completed",
		"st_no_show": "No show", "st_cancelled": "Cancelled",
		"called_banner": "Please proceed to counter", "cancel_btn": "Leave queue", "cancel_confirm": "Cancel your ticket and leave the queue?",
		"sound_on": "Sound alert enabled", "sound_enable": "Enable sound alert", "new_ticket": "Take another ticket",
		"board_now": "Now serving", "board_none": "Ready for next customer", "board_recent": "Recent calls",
		"board_services": "Waiting overview", "scan_qr": "Scan QR to join the queue", "no_services": "No active services",
		"speech_prefix": "Number", "speech_counter": "counter",
	},
	"es": {
		"join_title": "Pedir turno", "select_service": "Elige un servicio", "name_label": "Tu nombre (opcional)",
		"name_placeholder": "Ej. Laura", "take_ticket": "Obtener turno", "issuing": "Generando turno...",
		"waiting": "en espera", "min_est": "min aprox.", "closed_msg": "La cola está cerrada o en pausa temporalmente.",
		"full_msg": "Capacidad máxima alcanzada.", "active_banner": "Ya tienes un turno activo:", "open_ticket": "Abrir turno",
		"ticket_title": "Tu turno", "your_number": "Tu número", "service": "Servicio", "counter": "Puesto",
		"ahead": "Personas delante", "est_wait": "Espera estimada", "minutes": "min", "live": "EN VIVO",
		"st_waiting": "En espera", "st_called": "¡Es tu turno!", "st_serving": "En atención", "st_completed": "Completado",
		"st_no_show": "Ausente", "st_cancelled": "Cancelado",
		"called_banner": "Acércate al puesto indicado", "cancel_btn": "Salir de la cola", "cancel_confirm": "¿Seguro que quieres cancelar tu turno?",
		"sound_on": "Aviso sonoro activo", "sound_enable": "Activar aviso sonoro", "new_ticket": "Pedir otro turno",
		"board_now": "Turno actual", "board_none": "Listo para llamar", "board_recent": "Últimas llamadas",
		"board_services": "Estado de servicios", "scan_qr": "Escanea para pedir turno", "no_services": "Sin servicios activos",
		"speech_prefix": "Número", "speech_counter": "puesto",
	},
	"fr": {
		"join_title": "Prendre un ticket", "select_service": "Choisissez un service", "name_label": "Votre nom (optionnel)",
		"name_placeholder": "Ex. Camille", "take_ticket": "Prendre un numéro", "issuing": "Émission en cours...",
		"waiting": "en attente", "min_est": "min est.", "closed_msg": "La file d'attente est temporairement fermée ou en pause.",
		"full_msg": "Capacité maximale atteinte.", "active_banner": "Vous avez déjà un ticket actif :", "open_ticket": "Ouvrir le ticket",
		"ticket_title": "Votre ticket", "your_number": "Votre numéro", "service": "Service", "counter": "Guichet",
		"ahead": "Personnes avant vous", "est_wait": "Attente estimée", "minutes": "min", "live": "EN DIRECT",
		"st_waiting": "En attente", "st_called": "C'est votre tour !", "st_serving": "En cours", "st_completed": "Terminé",
		"st_no_show": "Absent", "st_cancelled": "Annulé",
		"called_banner": "Veuillez vous présenter au guichet", "cancel_btn": "Quitter la file", "cancel_confirm": "Annuler votre ticket et quitter la file ?",
		"sound_on": "Alerte sonore active", "sound_enable": "Activer l'alerte sonore", "new_ticket": "Prendre un autre ticket",
		"board_now": "Appel en cours", "board_none": "Prêt pour le prochain client", "board_recent": "Derniers appels",
		"board_services": "Aperçu des files", "scan_qr": "Scannez pour rejoindre la file", "no_services": "Aucun service actif",
		"speech_prefix": "Numéro", "speech_counter": "guichet",
	},
	"de": {
		"join_title": "Nummer ziehen", "select_service": "Service auswählen", "name_label": "Ihr Name (optional)",
		"name_placeholder": "z. B. Lukas", "take_ticket": "Ticket ziehen", "issuing": "Ticket wird erstellt...",
		"waiting": "wartend", "min_est": "Min. ca.", "closed_msg": "Die Warteschlange ist pausiert oder geschlossen.",
		"full_msg": "Maximale Kapazität erreicht.", "active_banner": "Sie haben bereits ein aktives Ticket:", "open_ticket": "Ticket öffnen",
		"ticket_title": "Ihr Ticket", "your_number": "Ihre Nummer", "service": "Service", "counter": "Schalter",
		"ahead": "Personen vor Ihnen", "est_wait": "Geschätzte Wartezeit", "minutes": "Min.", "live": "LIVE",
		"st_waiting": "Wartend", "st_called": "Sie sind dran!", "st_serving": "In Bearbeitung", "st_completed": "Abgeschlossen",
		"st_no_show": "Nicht erschienen", "st_cancelled": "Storniert",
		"called_banner": "Bitte begeben Sie sich zum Schalter", "cancel_btn": "Warteschlange verlassen", "cancel_confirm": "Ticket wirklich stornieren?",
		"sound_on": "Signalton aktiv", "sound_enable": "Signalton aktivieren", "new_ticket": "Neues Ticket ziehen",
		"board_now": "Aktueller Aufruf", "board_none": "Bereit für nächsten Aufruf", "board_recent": "Letzte Aufrufe",
		"board_services": "Wartebereich", "scan_qr": "QR scannen zum Einreihen", "no_services": "Keine aktiven Services",
		"speech_prefix": "Nummer", "speech_counter": "Schalter",
	},
	"pt-PT": {
		"join_title": "Tirar senha", "select_service": "Escolha um serviço", "name_label": "O seu nome (opcional)",
		"name_placeholder": "Ex. João", "take_ticket": "Tirar senha", "issuing": "A emitir senha...",
		"waiting": "em espera", "min_est": "min est.", "closed_msg": "A fila está em pausa ou fechada.",
		"full_msg": "Capacidade máxima atingida.", "active_banner": "Já tem uma senha ativa:", "open_ticket": "Abrir senha",
		"ticket_title": "A sua senha", "your_number": "O seu número", "service": "Serviço", "counter": "Balcão",
		"ahead": "Pessoas à sua frente", "est_wait": "Espera estimada", "minutes": "min", "live": "EM DIRETO",
		"st_waiting": "Em espera", "st_called": "É a sua vez!", "st_serving": "Em atendimento", "st_completed": "Concluído",
		"st_no_show": "Não compareceu", "st_cancelled": "Cancelada",
		"called_banner": "Dirija-se ao balcão indicado", "cancel_btn": "Sair da fila", "cancel_confirm": "Tem a certeza de que pretende cancelar a senha?",
		"sound_on": "Aviso sonoro ativo", "sound_enable": "Ativar aviso sonoro", "new_ticket": "Tirar nova senha",
		"board_now": "Atendimento atual", "board_none": "Pronto para chamar", "board_recent": "Últimas chamadas",
		"board_services": "Estado dos serviços", "scan_qr": "Leia o QR para entrar na fila", "no_services": "Sem serviços ativos",
		"speech_prefix": "Senha", "speech_counter": "balcão",
	},
	"pt-BR": {
		"join_title": "Retirar senha", "select_service": "Escolha um serviço", "name_label": "Seu nome (opcional)",
		"name_placeholder": "Ex. Ana", "take_ticket": "Pegar senha", "issuing": "Emitindo senha...",
		"waiting": "aguardando", "min_est": "min est.", "closed_msg": "A fila está pausada ou fechada no momento.",
		"full_msg": "Capacidade máxima atingida.", "active_banner": "Você já tem uma senha ativa:", "open_ticket": "Abrir senha",
		"ticket_title": "Sua senha", "your_number": "Seu número", "service": "Serviço", "counter": "Guichê",
		"ahead": "Pessoas na sua frente", "est_wait": "Espera estimada", "minutes": "min", "live": "AO VIVO",
		"st_waiting": "Aguardando", "st_called": "Sua vez!", "st_serving": "Em atendimento", "st_completed": "Concluído",
		"st_no_show": "Ausente", "st_cancelled": "Cancelada",
		"called_banner": "Dirija-se ao guichê indicado", "cancel_btn": "Sair da fila", "cancel_confirm": "Deseja cancelar sua senha?",
		"sound_on": "Alerta sonoro ativo", "sound_enable": "Ativar alerta sonoro", "new_ticket": "Retirar outra senha",
		"board_now": "Chamada atual", "board_none": "Pronto para chamar", "board_recent": "Últimas chamadas",
		"board_services": "Resumo das filas", "scan_qr": "Escaneie o QR para entrar na fila", "no_services": "Nenhum serviço ativo",
		"speech_prefix": "Senha", "speech_counter": "guichê",
	},
	"pl": {
		"join_title": "Pobierz numer", "select_service": "Wybierz usługę", "name_label": "Twoje imię (opcjonalnie)",
		"name_placeholder": "Np. Piotr", "take_ticket": "Pobierz bilet", "issuing": "Wydawanie biletu...",
		"waiting": "oczekujących", "min_est": "min szac.", "closed_msg": "Kolejka jest tymczasowo wstrzymana lub zamknięta.",
		"full_msg": "Osiągnięto limit kolejki.", "active_banner": "Masz już aktywny bilet:", "open_ticket": "Otwórz bilet",
		"ticket_title": "Twój bilet", "your_number": "Twój numer", "service": "Usługa", "counter": "Stanowisko",
		"ahead": "Osób przed Tobą", "est_wait": "Szacowany czas", "minutes": "min", "live": "NA ŻYWO",
		"st_waiting": "Oczekuje", "st_called": "Twoja kolej!", "st_serving": "Obsługiwany", "st_completed": "Zakończony",
		"st_no_show": "Nieobecny", "st_cancelled": "Anulowany",
		"called_banner": "Podejdź do wskazanego stanowiska", "cancel_btn": "Opuść kolejkę", "cancel_confirm": "Czy na pewno anulować bilet?",
		"sound_on": "Dźwięk włączony", "sound_enable": "Włącz powiadomienie dźwiękowe", "new_ticket": "Pobierz kolejny numer",
		"board_now": "Teraz obsługiwany", "board_none": "Gotowy na kolejnego klienta", "board_recent": "Ostatnie wywołania",
		"board_services": "Stan kolejek", "scan_qr": "Zeskanuj QR, aby dołączyć", "no_services": "Brak aktywnych usług",
		"speech_prefix": "Numer", "speech_counter": "stanowisko",
	},
	"ru": {
		"join_title": "Взять талон", "select_service": "Выберите услугу", "name_label": "Ваше имя (необязательно)",
		"name_placeholder": "Напр. Иван", "take_ticket": "Получить номер", "issuing": "Выдача талона...",
		"waiting": "в очереди", "min_est": "мин", "closed_msg": "Очередь временно закрыта или приостановлена.",
		"full_msg": "Очередь заполнена.", "active_banner": "У вас уже есть активный талон:", "open_ticket": "Открыть талон",
		"ticket_title": "Ваш талон", "your_number": "Ваш номер", "service": "Услуга", "counter": "Окно",
		"ahead": "Перед вами человек", "est_wait": "Ожидаемое время", "minutes": "мин", "live": "ОНЛАЙН",
		"st_waiting": "Ожидание", "st_called": "Ваша очередь!", "st_serving": "Обслуживается", "st_completed": "Завершено",
		"st_no_show": "Неявка", "st_cancelled": "Отменен",
		"called_banner": "Пройдите к указанному окну", "cancel_btn": "Покинуть очередь", "cancel_confirm": "Отменить ваш талон?",
		"sound_on": "Звук включен", "sound_enable": "Включить звук", "new_ticket": "Взять еще талон",
		"board_now": "Сейчас вызывается", "board_none": "Ожидание вызова", "board_recent": "Последние вызовы",
		"board_services": "Очередь по услугам", "scan_qr": "Сканируйте QR для записи", "no_services": "Нет активных услуг",
		"speech_prefix": "Номер", "speech_counter": "окно",
	},
	"zh": {
		"join_title": "扫码取号", "select_service": "选择服务项目", "name_label": "您的姓名（可选）",
		"name_placeholder": "例如：王明", "take_ticket": "立即取号", "issuing": "正在取号...",
		"waiting": "人等待", "min_est": "分钟预计", "closed_msg": "当前排队已暂停或关闭。",
		"full_msg": "当前排队人数已满。", "active_banner": "您已有正在等待的号码：", "open_ticket": "查看号码",
		"ticket_title": "我的排队号", "your_number": "您的号码", "service": "服务", "counter": "窗口",
		"ahead": "前面等待人数", "est_wait": "预计等待", "minutes": "分钟", "live": "实时",
		"st_waiting": "等待中", "st_called": "请您前往办理！", "st_serving": "办理中", "st_completed": "已完成",
		"st_no_show": "过号", "st_cancelled": "已取消",
		"called_banner": "请立即前往指定窗口", "cancel_btn": "取消排队", "cancel_confirm": "确定要取消当前号码吗？",
		"sound_on": "提示音已开启", "sound_enable": "开启提示音", "new_ticket": "再次取号",
		"board_now": "当前叫号", "board_none": "等待叫号", "board_recent": "最近叫号",
		"board_services": "各服务排队情况", "scan_qr": "扫码加入排队", "no_services": "暂无可用服务",
		"speech_prefix": "请", "speech_counter": "号窗口",
	},
	"hi": {
		"join_title": "टोकन लें", "select_service": "सेवा चुनें", "name_label": "आपका नाम (वैकल्पिक)",
		"name_placeholder": "उदा. राहुल", "take_ticket": "टोकन प्राप्त करें", "issuing": "टोकन जारी हो रहा है...",
		"waiting": "प्रतीक्षा में", "min_est": "मिनट अनुमानित", "closed_msg": "कतार अभी बंद या रुकी हुई है।",
		"full_msg": "कतार क्षमता पूरी हो गई है।", "active_banner": "आपका एक सक्रिय टोकन पहले से है:", "open_ticket": "टोकन खोलें",
		"ticket_title": "आपका टोकन", "your_number": "आपका नंबर", "service": "सेवा", "counter": "काउंटर",
		"ahead": "आपके आगे लोग", "est_wait": "अनुमानित प्रतीक्षा", "minutes": "मिनट", "live": "लाइव",
		"st_waiting": "प्रतीक्षा में", "st_called": "आपकी बारी है!", "st_serving": "सेवा जारी", "st_completed": "पूर्ण",
		"st_no_show": "अनुपस्थित", "st_cancelled": "रद्द",
		"called_banner": "कृपया काउंटर पर जाएं", "cancel_btn": "कतार छोड़ें", "cancel_confirm": "क्या आप टोकन रद्द करना चाहते हैं?",
		"sound_on": "ध्वनि अलर्ट चालू", "sound_enable": "ध्वनि अलर्ट चालू करें", "new_ticket": "नया टोकन लें",
		"board_now": "वर्तमान कॉल", "board_none": "अगली कॉल के लिए तैयार", "board_recent": "हाल की कॉल",
		"board_services": "प्रतीक्षा स्थिति", "scan_qr": "कतार में जुड़ने के लिए स्कैन करें", "no_services": "कोई सक्रिय सेवा नहीं",
		"speech_prefix": "नंबर", "speech_counter": "काउंटर",
	},
	"ja": {
		"join_title": "整理券を発券", "select_service": "サービスを選択", "name_label": "お名前（任意）",
		"name_placeholder": "例：佐藤", "take_ticket": "番号を取得", "issuing": "発券中...",
		"waiting": "組待ち", "min_est": "分待ち目安", "closed_msg": "現在受付を休止または終了しています。",
		"full_msg": "待機上限に達しました。", "active_banner": "有効な整理券があります：", "open_ticket": "整理券を開く",
		"ticket_title": "整理券", "your_number": "あなたの番号", "service": "サービス", "counter": "窓口",
		"ahead": "お待ちの人数", "est_wait": "予想待ち時間", "minutes": "分", "live": "リアルタイム",
		"st_waiting": "待機中", "st_called": "お呼び出し中です！", "st_serving": "対応中", "st_completed": "完了",
		"st_no_show": "不在", "st_cancelled": "キャンセル",
		"called_banner": "窓口までお越しください", "cancel_btn": "受付を取り消す", "cancel_confirm": "整理券をキャンセルしますか？",
		"sound_on": "音声通知オン", "sound_enable": "音声通知を有効化", "new_ticket": "別の番号を取る",
		"board_now": "現在のお呼び出し", "board_none": "呼び出し待機中", "board_recent": "最近の呼び出し",
		"board_services": "待ち状況", "scan_qr": "QRを読み取って順番待ち", "no_services": "有効なサービスがありません",
		"speech_prefix": "番号", "speech_counter": "番窓口",
	},
	"ar": {
		"join_title": "احصل على رقم", "select_service": "اختر الخدمة", "name_label": "اسمك (اختياري)",
		"name_placeholder": "مثال: أحمد", "take_ticket": "حجز الدور", "issuing": "جارٍ إصدار التذكرة...",
		"waiting": "في الانتظار", "min_est": "دقيقة تقديرياً", "closed_msg": "قائمة الانتظار مغلقة أو متوقفة مؤقتاً.",
		"full_msg": "تم الوصول للحد الأقصى للانتظار.", "active_banner": "لديك تذكرة نشطة بالفعل:", "open_ticket": "فتح التذكرة",
		"ticket_title": "تذكرتك", "your_number": "رقمك", "service": "الخدمة", "counter": "الشباك",
		"ahead": "الأشخاص أمامك", "est_wait": "الانتظار المتوقع", "minutes": "دقيقة", "live": "مباشر",
		"st_waiting": "في الانتظار", "st_called": "حان دورك!", "st_serving": "قيد الخدمة", "st_completed": "مكتمل",
		"st_no_show": "لم يحضر", "st_cancelled": "ملغى",
		"called_banner": "يرجى التوجه إلى الشباك المحدد", "cancel_btn": "مغادرة الدور", "cancel_confirm": "هل تريد إلغاء تذكرتك؟",
		"sound_on": "التنبيه الصوتي مفعّل", "sound_enable": "تفعيل التنبيه الصوتي", "new_ticket": "حجز رقم جديد",
		"board_now": "النداء الحالي", "board_none": "جاهز للنداء التالي", "board_recent": "أحدث النداءات",
		"board_services": "حالة الانتظار", "scan_qr": "امسح الرمز للانضمام للدور", "no_services": "لا توجد خدمات نشطة",
		"speech_prefix": "رقم", "speech_counter": "شباك",
	},
	"he": {
		"join_title": "קבל מספר", "select_service": "בחר שירות", "name_label": "שמך (אופציונלי)",
		"name_placeholder": "למשל דוד", "take_ticket": "קח מספר", "issuing": "מנפיק מספר...",
		"waiting": "ממתינים", "min_est": "דקות משוער", "closed_msg": "התור מושהה או סגור כעת.",
		"full_msg": "התור הגיע לקיבולת המרבית.", "active_banner": "כבר יש לך כרטיס פעיל:", "open_ticket": "פתח כרטיס",
		"ticket_title": "התור שלך", "your_number": "המספר שלך", "service": "שירות", "counter": "עמדה",
		"ahead": "ממתינים לפניך", "est_wait": "זמן המתנה משוער", "minutes": "דק׳", "live": "חי",
		"st_waiting": "בהמתנה", "st_called": "הגיע תורך!", "st_serving": "בטיפול", "st_completed": "הושלם",
		"st_no_show": "לא הגיע", "st_cancelled": "בוטל",
		"called_banner": "נא לגשת לעמדה המצוינת", "cancel_btn": "עזוב את התור", "cancel_confirm": "האם לבטל את התור שלך?",
		"sound_on": "התראה קולית פעילה", "sound_enable": "הפעל התראה קולית", "new_ticket": "קח מספר נוסף",
		"board_now": "קריאה נוכחית", "board_none": "מוכן לקריאה הבאה", "board_recent": "קריאות אחרונות",
		"board_services": "מצב התורים", "scan_qr": "סרוק להצטרפות לתור", "no_services": "אין שירותים פעילים",
		"speech_prefix": "מספר", "speech_counter": "עמדה",
	},
}

func detectPublicLocale(r *http.Request, defaultLocale string) string {
	if q := strings.TrimSpace(r.URL.Query().Get("locale")); q != "" {
		if norm, ok := normalizeSupportedLocale(q); ok {
			return norm
		}
	}
	if al := strings.TrimSpace(r.Header.Get("Accept-Language")); al != "" {
		for _, part := range strings.Split(al, ",") {
			tag := strings.TrimSpace(strings.Split(part, ";")[0])
			if norm, ok := normalizeSupportedLocale(tag); ok {
				return norm
			}
			if idx := strings.IndexByte(tag, '-'); idx > 0 {
				if norm, ok := normalizeSupportedLocale(tag[:idx]); ok {
					return norm
				}
			}
		}
	}
	if norm, ok := normalizeSupportedLocale(defaultLocale); ok {
		return norm
	}
	return "en"
}

func isQueueLocaleRTL(loc string) bool {
	return loc == "ar" || loc == "he"
}

func queueStr(loc, key string) string {
	if d, ok := queuePublicI18n[loc]; ok {
		if v, exists := d[key]; exists {
			return v
		}
	}
	return queuePublicI18n["en"][key]
}
