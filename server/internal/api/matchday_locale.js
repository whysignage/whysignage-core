// Compatibility adapter for the original signed Matchday 0.2.0 display only.
(function () {
'use strict';
// Lookup is restricted to UI strings. Team, event and sponsor names are data.
function matchCopy(language) {
  const locales = ["it","en","es","fr","de","pt-PT","pt-BR","pl","ru","zh","hi","ja","ar","he"];
  const rows = [
    ["Tabellone partita","Scoreboard","Marcador","Tableau de score","Anzeigetafel","Marcador","Placar","Tablica wyników","Табло","记分牌","स्कोरबोर्ड","スコアボード","لوحة النتائج","לוח תוצאות"],
    ["Regia pronta","Control desk ready","Control listo","Régie prête","Steuerung bereit","Controlo pronto","Controle pronto","Panel gotowy","Пульт готов","控制台已就绪","नियंत्रण तैयार","操作準備完了","لوحة التحكم جاهزة","לוח הבקרה מוכן"],
    ["Tabellone in attesa…","Waiting for match data…","Esperando datos del partido…","En attente des données du match…","Warten auf Spieldaten…","A aguardar dados do jogo…","Aguardando dados do jogo…","Oczekiwanie na dane meczu…","Ожидание данных матча…","等待比赛数据…","मैच डेटा की प्रतीक्षा…","試合データを待機中…","بانتظار بيانات المباراة…","בהמתנה לנתוני המשחק…"],
    ["Segnale perso · ultimo dato","Signal lost · last known score","Sin señal · último marcador","Signal perdu · dernier score","Signal verloren · letzter Spielstand","Sem sinal · último resultado","Sem sinal · último resultado","Brak sygnału · ostatni wynik","Нет сигнала · последний счёт","信号丢失 · 上次比分","सिग्नल नहीं · पिछला स्कोर","信号なし・直前の得点","انقطع الاتصال · آخر نتيجة","האות אבד · תוצאה אחרונה"],
    ["TEMPO","Half","Parte","Mi-temps","Halbzeit","Parte","Tempo","Połowa","Тайм","半场","हाफ़","ハーフ","الشوط","מחצית"],
    ["QUARTO","Quarter","Cuarto","Quart-temps","Viertel","Período","Quarto","Kwarta","Четверть","节","क्वार्टर","クォーター","الربع","רבע"],
    ["PERIODO","Period","Periodo","Période","Drittel","Período","Período","Tercja","Период","局","पीरियड","ピリオド","الفترة","שליש"],
    ["FINALE","Final","Final","Terminé","Endstand","Fim","Fim","Koniec","Итог","完场","समाप्त","試合終了","انتهت المباراة","סיום"],
    ["Pausa","Pause","Pausa","Pause","Pause","Pausa","Pausa","Pauza","Пауза","暂停","रोकें","一時停止","إيقاف مؤقت","השהיה"],
    ["Falli","Fouls","Faltas","Fautes","Fouls","Faltas","Faltas","Faule","Фолы","犯规","फ़ाउल","ファウル","الأخطاء","עבירות"],
    ["Angoli","Corners","Córneres","Corners","Ecken","Cantos","Escanteios","Rzuty rożne","Угловые","角球","कॉर्नर","CK","الركنيات","קרנות"],
    ["Sostituzione","Substitution","Cambio","Remplacement","Wechsel","Substituição","Substituição","Zmiana","Замена","换人","खिलाड़ी बदलें","選手交代","تبديل","חילוף"],
    ["Controllo VAR","VAR check","Revisión VAR","Vérification VAR","VAR-Prüfung","Revisão do VAR","Revisão do VAR","Weryfikacja VAR","Проверка ВАР","VAR 检查","VAR समीक्षा","VARチェック","مراجعة الفيديو","בדיקת VAR"],
    ["Sport","Sport","Deporte","Sport","Sportart","Desporto","Esporte","Dyscyplina","Вид спорта","运动项目","खेल","競技","الرياضة","ענף ספורט"],
    ["Basket","Basketball","Baloncesto","Basket-ball","Basketball","Basquetebol","Basquete","Koszykówka","Баскетбол","篮球","बास्केटबॉल","バスケットボール","كرة السلة","כדורסל"],
    ["Pallavolo","Volleyball","Voleibol","Volley-ball","Volleyball","Voleibol","Vôlei","Siatkówka","Волейбол","排球","वॉलीबॉल","バレーボール","الكرة الطائرة","כדורעף"],
    ["Tennis tavolo","Table tennis","Tenis de mesa","Tennis de table","Tischtennis","Ténis de mesa","Tênis de mesa","Tenis stołowy","Настольный теннис","乒乓球","टेबल टेनिस","卓球","تنس الطاولة","טניס שולחן"],
    ["Rigore","Penalty","Penalti","Penalty","Elfmeter","Penálti","Pênalti","Rzut karny","Пенальти","点球","पेनल्टी","PK","ركلة جزاء","פנדל"],
    ["Fuorigioco","Offside","Fuera de juego","Hors-jeu","Abseits","Fora de jogo","Impedimento","Spalony","Офсайд","越位","ऑफ़साइड","オフサイド","تسلل","נבדל"],
    ["Possesso","Possession","Posesión","Possession","Ballbesitz","Posse de bola","Posse de bola","Posiadanie","Владение","控球","कब्ज़ा","ボール保持","استحواذ","החזקה בכדור"],
    ["Vincitore","Winner","Ganador","Vainqueur","Sieger","Vencedor","Vencedor","Zwycięzca","Победитель","胜方","विजेता","勝者","الفائز","מנצח"],
    ["Servizio","Serve","Saque","Service","Aufschlag","Serviço","Saque","Zagrywka","Подача","发球","सर्विस","サーブ","إرسال","הגשה"],
    ["SUPPL.","OT","Prórroga","Prolongation","Verlängerung","Prolongamento","Prorrogação","Dogrywka","Доп. время","加时","अतिरिक्त समय","延長","وقت إضافي","הארכה"],
    ["Cronometro di gara","Game clock","Reloj de partido","Chronomètre de jeu","Spieluhr","Relógio de jogo","Relógio de jogo","Zegar meczu","Игровое время","比赛计时器","मैच टाइमर","試合時計","ساعة المباراة","שעון משחק"],
    ["Cronometro di tiro","Shot clock","Reloj de tiro","Chronomètre de tir","Wurfuhr","Relógio de lançamento","Relógio de arremesso","Zegar akcji","Время атаки","进攻计时器","शॉट क्लॉक","ショットクロック","ساعة التسديد","שעון זריקות"],
    ["Tiri","Shots","Tiros","Tirs","Schüsse","Remates","Finalizações","Strzały","Броски","射门","शॉट","シュート","تسديدات","בעיטות"],
    ["Espulsione","Exclusion","Exclusión","Exclusion","Ausschluss","Exclusão","Exclusão","Wykluczenie","Удаление","罚出","निष्कासन","退水","استبعاد","הרחקה"],
    ["Trasformazione","Conversion","Transformación","Transformation","Erhöhung","Conversão","Conversão","Podwyższenie","Реализация","附加踢球","कन्वर्ज़न","コンバージョン","تحويل","המרה"],
    ["In battuta","At bat","Al bate","À la batte","Am Schlag","Ao taco","No bastão","Na pałce","На бите","进攻方","बल्लेबाज़ी","攻撃","عند الضرب","בחבטה"],
    ["In difesa","Fielding","En defensa","En défense","In der Defensive","Na defesa","Na defesa","W obronie","В защите","防守方","फ़ील्डिंग","守備","في الدفاع","בהגנה"],
    ["Blu","Blue card","Azul","Carton bleu","Blau","Azul","Azul","Niebieska kartka","Синяя","蓝牌","नीला कार्ड","ブルーカード","بطاقة زرقاء","כחול"],
    ["Passivo","Passive play","Juego pasivo","Jeu passif","Passives Spiel","Jogo passivo","Jogo passivo","Gra pasywna","Пассивная игра","消极比赛","निष्क्रिय खेल","パッシブプレー","لعب سلبي","משחק פסיבי"],
    ["Occupazione basi","Bases occupied","Bases ocupadas","Bases occupées","Besetzte Bases","Bases ocupadas","Bases ocupadas","Zajęte bazy","Занятые базы","垒上跑者","भरे बेस","走者状況","القواعد المشغولة","בסיסים תפוסים"],
    ["UOMO IN PIÙ","Player advantage","Superioridad numérica","Supériorité numérique","Überzahl","Superioridade numérica","Superioridade numérica","Przewaga liczebna","Численное преимущество","多打少","संख्यात्मक बढ़त","数的優位","تفوق عددي","יתרון מספרי"],
    ["TEMPO SCADUTO · PALLA VIVA","Time expired · ball in play","Tiempo cumplido · balón en juego","Temps écoulé · ballon en jeu","Zeit abgelaufen · Ball im Spiel","Tempo esgotado · bola em jogo","Tempo esgotado · bola em jogo","Czas minął · piłka w grze","Время истекло · мяч в игре","时间已到 · 活球","समय समाप्त · गेंद खेल में","時間終了・プレー継続","انتهى الوقت · الكرة في اللعب","הזמן תם · הכדור במשחק"],
    ["TIRO LIBERO","Free kick","Tiro libre","Coup franc","Freistoß","Livre direto","Tiro livre","Rzut wolny","Штрафной удар","任意球","फ़्री किक","フリーキック","ركلة حرة","בעיטה חופשית"],
    ["Gol in partita","Match goals","Goles en el partido","Buts en match","Tore im Spiel","Golos no jogo","Gols no jogo","Gole w meczu","Голы в матче","比赛进球","मैच में गोल","試合中の得点","أهداف المباراة","שערי המשחק"],
    ["Regia","Match control","Control del partido","Régie du match","Spielsteuerung","Controlo do jogo","Controle do jogo","Sterowanie meczem","Управление матчем","比赛控制台","मैच नियंत्रण","試合操作卓","لوحة التحكم بالمباراة","ניהול המשחק"],
    ["Tabellone connesso","Control desk ready","Control listo","Régie prête","Steuerung bereit","Controlo pronto","Controle pronto","Panel gotowy","Пульт готов","控制台已就绪","नियंत्रण तैयार","操作準備完了","لوحة التحكم جاهزة","לוח הבקרה מוכן"],
    ["Sost","Substitution","Cambio","Remplacement","Wechsel","Substituição","Substituição","Zmiana","Замена","换人","खिलाड़ी बदलें","選手交代","تبديل","חילוף"],
    ["Fallo","Fouls","Faltas","Fautes","Fouls","Faltas","Faltas","Faule","Фолы","犯规","फ़ाउल","ファウル","الأخطاء","עבירות"],
    ["PAUSA","Pause","Pausa","Pause","Pause","Pausa","Pausa","Pauza","Пауза","暂停","रोकें","一時停止","إيقاف مؤقت","השהיה"],
    ["INTERVALLO","Break","Descanso","Pause","Spielpause","Intervalo","Intervalo","Przerwa","Перерыв","中场休息","मध्यांतर","インターバル","استراحة","הפסקה"],
    ["Rigori","Penalty","Penalti","Penalty","Elfmeter","Penálti","Pênalti","Rzut karny","Пенальти","点球","पेनल्टी","PK","ركلة جزاء","פנדל"],
    ["PORTA VUOTA","Empty net","Portería vacía","Cage vide","Leeres Tor","Baliza vazia","Gol vazio","Pusta bramka","Пустые ворота","空门","खाली गोल","無人ゴール","مرمى خالٍ","שער ריק"],
    ["Mete","Try","Ensayo","Essai","Versuch","Ensaio","Try","Przyłożenie","Попытка","达阵","ट्राई","トライ","محاولة","טריי"],
    ["POSSESSO","Possession","Posesión","Possession","Ballbesitz","Posse de bola","Posse de bola","Posiadanie","Владение","控球","कब्ज़ा","ボール保持","استحواذ","החזקה בכדור"],
    ["TIRO","Shot clock","Reloj de tiro","Chronomètre de tir","Wurfuhr","Relógio de lançamento","Relógio de arremesso","Zegar akcji","Время атаки","进攻计时器","शॉट क्लॉक","ショットクロック","ساعة التسديد","שעון זריקות"],
    ["Tiro","Shots","Tiros","Tirs","Schüsse","Remates","Finalizações","Strzały","Броски","射门","शॉट","シュート","تسديدات","בעיטות"],
    ["G","🟨","🟨","🟨","🟨","🟨","🟨","🟨","🟨","🟨","🟨","🟨","🟨","🟨"],
    ["R","🟥","🟥","🟥","🟥","🟥","🟥","🟥","🟥","🟥","🟥","🟥","🟥","🟥"]
  ];
  const requested = String(language || 'en').replace('_', '-').toLowerCase();
  const locale = locales.find(code => code.toLowerCase() === requested)
    || (requested.split('-')[0] === 'pt' ? 'pt-PT' : locales.find(code => code === requested.split('-')[0])) || 'en';
  const column = locales.indexOf(locale);
  const words = new Map(rows.map(row => [row[0], row[column]]));
  const tr = input => {
    const key = String(input).trim();
    if (words.has(key)) return words.get(key);
    const prefix = key.match(/^([⌁▣✦Ⅱ▶↶✕+●]+\s*)(.+)$/u);
    if (prefix && words.has(prefix[2])) return prefix[1] + words.get(prefix[2]);
    return input;
  };
  function localize(root) {
    root.lang = locale;
    root.dir = ['ar','he'].includes(locale) ? 'rtl' : 'ltr';
    for (const el of root.querySelectorAll('label,span,button,option,summary,h1,h2,p,a,strong,div,[aria-label]')) {
      if (el.hasAttribute('aria-label')) el.setAttribute('aria-label', tr(el.getAttribute('aria-label')));
      if (el.tagName === 'OPTION' && !el.hasAttribute('value')) el.value = el.value;
      for (const node of el.childNodes) {
        if (node.nodeType === 3 && node.data.trim()) node.data = tr(node.data);
      }
    }
  }
  return { tr, localize, locale };
}

const {tr,localize}=matchCopy(navigator.language);
localize(document.body);
document.documentElement.lang=document.body.lang;
document.documentElement.dir=document.body.dir;
document.title=tr('Tabellone partita');

// Only the renderer's own labels are localized. Never inspect team names,
// the sponsor, the event name or operator-provided text.
const original = setText;
setText = function (node, value) {
  let text = String(value);
  if (node === health) text = tr(text);
  if (node === period) {
    text = text.replace(/^(TEMPO|QUARTO|PERIODO|SUPPL[.]|Pallavolo|Tennis tavolo|Rigori)(?= |$)/, key =>
      tr(key === 'TEMPO' && state?.water ? 'QUARTO' : key))
      .replace(/(FINALE|INTERVALLO|PAUSA|Pausa)$/, key => tr(key));
  }
  if (node.classList.contains('stat')) {
    text = text.replace(/(^| · )(Falli|Angoli|G|R|Sost|Mete|Tiri|Vincitore|Possesso|Servizio|In battuta|In difesa|PORTA VUOTA)(?= |$)/g,
      (_, sep, key) => sep + tr(key));
  }
  original(node, text);
};
clock.setAttribute('aria-label', tr('Cronometro di gara'));
shot.setAttribute('aria-label', tr('Cronometro di tiro'));
})();
