package api

var trainPublicI18n = map[string]map[string]string{
	"it": {
		"departures": "PARTENZE", "arrivals": "ARRIVI", "train": "TRENO", "operator": "OPERATORE",
		"destination": "DESTINAZIONE / PROVENIENZA", "time": "ORARIO", "platform": "BINARIO",
		"status": "STATO", "on_time": "IN ORARIO", "boarding": "IN PARTENZA", "delayed": "RITARDO",
		"departed": "PARTITO", "arrived": "ARRIVATO", "cancelled": "CANCELLATO",
		"sound_on": "Audio Meccanico Attivo", "sound_off": "Attiva Suono Palette", "shuttle": "NAVETTA",
	},
	"en": {
		"departures": "DEPARTURES", "arrivals": "ARRIVALS", "train": "TRAIN", "operator": "OPERATOR",
		"destination": "DESTINATION / ORIGIN", "time": "TIME", "platform": "PLATFORM",
		"status": "STATUS", "on_time": "ON TIME", "boarding": "BOARDING", "delayed": "DELAYED",
		"departed": "DEPARTED", "arrived": "ARRIVED", "cancelled": "CANCELLED",
		"sound_on": "Flap Audio On", "sound_off": "Enable Flap Sound", "shuttle": "SHUTTLE",
	},
	"es": {
		"departures": "SALIDAS", "arrivals": "LLEGADAS", "train": "TREN", "operator": "OPERADOR",
		"destination": "DESTINO / ORIGEN", "time": "HORA", "platform": "ANDÉN",
		"status": "ESTADO", "on_time": "A TIEMPO", "boarding": "SALIENDO", "delayed": "RETRASO",
		"departed": "SALIDO", "arrived": "LLEGADO", "cancelled": "CANCELADO",
		"sound_on": "Sonido Activo", "sound_off": "Activar Sonido", "shuttle": "SHUTTLE",
	},
	"fr": {
		"departures": "DÉPARTS", "arrivals": "ARRIVÉES", "train": "TRAIN", "operator": "OPÉRATEUR",
		"destination": "DESTINATION / ORIGINE", "time": "HEURE", "platform": "QUAI",
		"status": "STATUT", "on_time": "À L'HEURE", "boarding": "DÉPART IMMINENT", "delayed": "RETARDÉ",
		"departed": "PARTI", "arrived": "ARRIVÉ", "cancelled": "SUPPRIMÉ",
		"sound_on": "Son Activé", "sound_off": "Activer le Son", "shuttle": "NAVETTE",
	},
	"de": {
		"departures": "ABFAHRT", "arrivals": "ANKUNFT", "train": "ZUG", "operator": "BETREIBER",
		"destination": "ZIEL / HERKUNFT", "time": "ZEIT", "platform": "GLEIS",
		"status": "STATUS", "on_time": "PÜNKTLICH", "boarding": "EINSTEIGEN", "delayed": "VERSPÄTET",
		"departed": "ABGEFAHREN", "arrived": "ANGEKOMMEN", "cancelled": "AUSFALL",
		"sound_on": "Klappton Ein", "sound_off": "Klappton Aktivieren", "shuttle": "SHUTTLE",
	},
	"pt-PT": {
		"departures": "PARTIDAS", "arrivals": "CHEGADAS", "train": "COMBOIO", "operator": "OPERADOR",
		"destination": "DESTINO / ORIGEM", "time": "HORA", "platform": "LINHA",
		"status": "ESTADO", "on_time": "A HORAS", "boarding": "EMBARQUE", "delayed": "ATRASADO",
		"departed": "PARTIU", "arrived": "CHEGOU", "cancelled": "SUPRIMIDO",
		"sound_on": "Som Ativo", "sound_off": "Ativar Som", "shuttle": "SHUTTLE",
	},
	"pt-BR": {
		"departures": "PARTIDAS", "arrivals": "CHEGADAS", "train": "TREM", "operator": "OPERADORA",
		"destination": "DESTINO / ORIGEM", "time": "HORÁRIO", "platform": "PLATAFORMA",
		"status": "STATUS", "on_time": "NO HORÁRIO", "boarding": "EMBARQUE", "delayed": "ATRASADO",
		"departed": "PARTIU", "arrived": "CHEGOU", "cancelled": "CANCELADO",
		"sound_on": "Som Ativo", "sound_off": "Ativar Som", "shuttle": "TRANSFER",
	},
	"pl": {
		"departures": "ODJAZDY", "arrivals": "PRZYJAZDY", "train": "POCIĄG", "operator": "PRZEWOŹNIK",
		"destination": "KIERUNEK / STACJA", "time": "CZAS", "platform": "PERON",
		"status": "STATUS", "on_time": "PLANOWO", "boarding": "ODJAZD", "delayed": "OPÓŹNIONY",
		"departed": "ODJECHAŁ", "arrived": "PRZYJECHAŁ", "cancelled": "ODWOŁANY",
		"sound_on": "Dźwięk Wł.", "sound_off": "Włącz Dźwięk", "shuttle": "BUS",
	},
	"ru": {
		"departures": "ОТПРАВЛЕНИЕ", "arrivals": "ПРИБЫТИЕ", "train": "ПОЕЗД", "operator": "ПЕРЕВОЗЧИК",
		"destination": "НАПРАВЛЕНИЕ", "time": "ВРЕМЯ", "platform": "ПУТЬ",
		"status": "СТАТУС", "on_time": "ПО РАСП", "boarding": "ПОСАДКА", "delayed": "ЗАДЕРЖАН",
		"departed": "ОТПРАВЛЕН", "arrived": "ПРИБЫЛ", "cancelled": "ОТМЕНЁН",
		"sound_on": "Звук Вкл", "sound_off": "Включить Звук", "shuttle": "ШАТТЛ",
	},
	"zh": {
		"departures": "出发列车", "arrivals": "到达列车", "train": "车次", "operator": "运营商",
		"destination": "终点站 / 始发站", "time": "时刻", "platform": "站台",
		"status": "状态", "on_time": "正点", "boarding": "正在检票", "delayed": "晚点",
		"departed": "已发车", "arrived": "已到达", "cancelled": "停运",
		"sound_on": "翻页音效已开启", "sound_off": "开启翻页音效", "shuttle": "接驳车",
	},
	"hi": {
		"departures": "प्रस्थान", "arrivals": "आगमन", "train": "ट्रेन", "operator": "ऑपरेटर",
		"destination": "गंतव्य / मूल", "time": "समय", "platform": "प्लेटफ़ॉर्म",
		"status": "स्थिति", "on_time": "समय पर", "boarding": "बोर्डिंग", "delayed": "देरी",
		"departed": "रवाना", "arrived": "पहुंची", "cancelled": "रद्द",
		"sound_on": "ध्वनि चालू", "sound_off": "ध्वनि चालू करें", "shuttle": "शटल",
	},
	"ja": {
		"departures": "発車案内", "arrivals": "到着案内", "train": "列車名", "operator": "鉄道会社",
		"destination": "行先 / 始発", "time": "時刻", "platform": "番線",
		"status": "状況", "on_time": "定刻", "boarding": "乗車中", "delayed": "遅れ",
		"departed": "発車済", "arrived": "到着済", "cancelled": "運休",
		"sound_on": "フリップ音 ON", "sound_off": "フリップ音を鳴らす", "shuttle": "シャトル",
	},
	"ar": {
		"departures": "المغادرة", "arrivals": "الوصول", "train": "القطار", "operator": "المشغل",
		"destination": "الوجهة / الأصل", "time": "الوقت", "platform": "الرصيف",
		"status": "الحالة", "on_time": "في الموعد", "boarding": "الصعود", "delayed": "متأخر",
		"departed": "غادر", "arrived": "وصل", "cancelled": "ملغى",
		"sound_on": "الصوت مفعّل", "sound_off": "تفعيل صوت اللوحة", "shuttle": "حافلة",
	},
	"he": {
		"departures": "יוצאות", "arrivals": "מגיעות", "train": "רכבת", "operator": "מפעיל",
		"destination": "יעד / מוצא", "time": "שעה", "platform": "רציף",
		"status": "סטטוס", "on_time": "בזמן", "boarding": "עלייה לרכבת", "delayed": "עיכוב",
		"departed": "יצאה", "arrived": "הגיעה", "cancelled": "בוטלה",
		"sound_on": "צליל פועל", "sound_off": "הפעל צליל לוח", "shuttle": "שאטל",
	},
}

func trainText(loc, key string) string {
	if tbl, ok := trainPublicI18n[loc]; ok {
		if val, exists := tbl[key]; exists {
			return val
		}
	}
	if val, exists := trainPublicI18n["en"][key]; exists {
		return val
	}
	return key
}
