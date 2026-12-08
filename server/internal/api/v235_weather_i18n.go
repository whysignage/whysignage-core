package api

var weatherPublicI18n = map[string]map[string]string{
	"it": {
		"clear": "Sereno", "partly_cloudy": "Parzialmente nuvoloso", "cloudy": "Nuvoloso",
		"rain": "Pioggia", "storm": "Temporale", "snow": "Neve", "fog": "Nebbia", "wind": "Ventoso",
		"feels_like": "Percepita", "wind_lbl": "Vento", "humidity": "Umidità", "pressure": "Pressione",
		"uv_index": "Indice UV", "hourly": "Prossime ore", "forecast": "Previsioni", "updated": "Aggiornato",
	},
	"en": {
		"clear": "Clear Sky", "partly_cloudy": "Partly Cloudy", "cloudy": "Cloudy",
		"rain": "Rain", "storm": "Thunderstorm", "snow": "Snow", "fog": "Fog", "wind": "Windy",
		"feels_like": "Feels like", "wind_lbl": "Wind", "humidity": "Humidity", "pressure": "Pressure",
		"uv_index": "UV Index", "hourly": "Next Hours", "forecast": "5-Day Forecast", "updated": "Updated",
	},
	"es": {
		"clear": "Despejado", "partly_cloudy": "Parcialmente nublado", "cloudy": "Nublado",
		"rain": "Lluvia", "storm": "Tormenta", "snow": "Nieve", "fog": "Niebla", "wind": "Ventoso",
		"feels_like": "Sensación", "wind_lbl": "Viento", "humidity": "Humedad", "pressure": "Presión",
		"uv_index": "Índice UV", "hourly": "Próximas horas", "forecast": "Pronóstico", "updated": "Actualizado",
	},
	"fr": {
		"clear": "Ciel dégagé", "partly_cloudy": "Partiellement nuageux", "cloudy": "Nuageux",
		"rain": "Pluie", "storm": "Orage", "snow": "Neige", "fog": "Brouillard", "wind": "Venteux",
		"feels_like": "Ressenti", "wind_lbl": "Vent", "humidity": "Humidité", "pressure": "Pression",
		"uv_index": "Indice UV", "hourly": "Prochaines heures", "forecast": "Prévisions", "updated": "Mis à jour",
	},
	"de": {
		"clear": "Klar", "partly_cloudy": "Leicht bewölkt", "cloudy": "Bewölkt",
		"rain": "Regen", "storm": "Gewitter", "snow": "Schnee", "fog": "Nebel", "wind": "Windig",
		"feels_like": "Gefühlt", "wind_lbl": "Wind", "humidity": "Luftfeuchtigkeit", "pressure": "Luftdruck",
		"uv_index": "UV-Index", "hourly": "Nächste Stunden", "forecast": "Vorhersage", "updated": "Aktualisiert",
	},
	"pt-PT": {
		"clear": "Céu limpo", "partly_cloudy": "Parcialmente nublado", "cloudy": "Nublado",
		"rain": "Chuva", "storm": "Trovoada", "snow": "Neve", "fog": "Nevoeiro", "wind": "Ventoso",
		"feels_like": "Sensação", "wind_lbl": "Vento", "humidity": "Humidade", "pressure": "Pressão",
		"uv_index": "Índice UV", "hourly": "Próximas horas", "forecast": "Previsão", "updated": "Atualizado",
	},
	"pt-BR": {
		"clear": "Céu limpo", "partly_cloudy": "Parcialmente nublado", "cloudy": "Nublado",
		"rain": "Chuva", "storm": "Tempestade", "snow": "Neve", "fog": "Nevoeiro", "wind": "Ventania",
		"feels_like": "Sensação", "wind_lbl": "Vento", "humidity": "Umidade", "pressure": "Pressão",
		"uv_index": "Índice UV", "hourly": "Próximas horas", "forecast": "Previsão", "updated": "Atualizado",
	},
	"pl": {
		"clear": "Bezchmurnie", "partly_cloudy": "Częściowe zachmurzenie", "cloudy": "Pochmurno",
		"rain": "Deszcz", "storm": "Burza", "snow": "Śnieg", "fog": "Mgła", "wind": "Wietrznie",
		"feels_like": "Odczuwalna", "wind_lbl": "Wiatr", "humidity": "Wilgotność", "pressure": "Ciśnienie",
		"uv_index": "Indeks UV", "hourly": "Najbliższe godziny", "forecast": "Prognoza", "updated": "Zaktualizowano",
	},
	"ru": {
		"clear": "Ясно", "partly_cloudy": "Переменная облачность", "cloudy": "Облачно",
		"rain": "Дождь", "storm": "Гроза", "snow": "Снег", "fog": "Туман", "wind": "Ветрено",
		"feels_like": "Ощущается", "wind_lbl": "Ветер", "humidity": "Влажность", "pressure": "Давление",
		"uv_index": "УФ-индекс", "hourly": "Ближайшие часы", "forecast": "Прогноз", "updated": "Обновлено",
	},
	"zh": {
		"clear": "晴朗", "partly_cloudy": "多云", "cloudy": "阴天",
		"rain": "降雨", "storm": "雷暴", "snow": "降雪", "fog": "大雾", "wind": "大风",
		"feels_like": "体感温度", "wind_lbl": "风速", "humidity": "湿度", "pressure": "气压",
		"uv_index": "紫外线", "hourly": "逐小时预报", "forecast": "未来预报", "updated": "更新时间",
	},
	"hi": {
		"clear": "साफ़ आसमान", "partly_cloudy": "आंशिक बादल", "cloudy": "बादल",
		"rain": "बारिश", "storm": "आंधी-तूफान", "snow": "बर्फबारी", "fog": "कोहरा", "wind": "तेज़ हवा",
		"feels_like": "महसूस तापमान", "wind_lbl": "हवा", "humidity": "नमी", "pressure": "दबाव",
		"uv_index": "यूवी इंडेक्स", "hourly": "अगले घंटे", "forecast": "पूर्वानुमान", "updated": "अपडेट",
	},
	"ja": {
		"clear": "晴れ", "partly_cloudy": "晴れ時々曇り", "cloudy": "曇り",
		"rain": "雨", "storm": "雷雨", "snow": "雪", "fog": "霧", "wind": "強風",
		"feels_like": "体感", "wind_lbl": "風速", "humidity": "湿度", "pressure": "気圧",
		"uv_index": "UV指数", "hourly": "時間別予報", "forecast": "週間予報", "updated": "更新",
	},
	"ar": {
		"clear": "سماء صافية", "partly_cloudy": "غائم جزئياً", "cloudy": "غائم",
		"rain": "مطر", "storm": "عاصفة رعدية", "snow": "ثلج", "fog": "ضباب", "wind": "عاصف",
		"feels_like": "المحسوسة", "wind_lbl": "الرياح", "humidity": "الرطوبة", "pressure": "الضغط",
		"uv_index": "مؤشر UV", "hourly": "الساعات القادمة", "forecast": "التوقعات", "updated": "آخر تحديث",
	},
	"he": {
		"clear": "שמיים בהירים", "partly_cloudy": "מעונן חלקית", "cloudy": "מעונן",
		"rain": "גשם", "storm": "סופת רעמים", "snow": "שלג", "fog": "ערפל", "wind": "רוחות",
		"feels_like": "מרגיש כמו", "wind_lbl": "רוח", "humidity": "לחות", "pressure": "לחץ",
		"uv_index": "מדד UV", "hourly": "השעות הקרובות", "forecast": "תחזית", "updated": "עודכן",
	},
}
