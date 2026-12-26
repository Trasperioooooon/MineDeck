// 时区在南半球还是北半球：节日飘雪按半球分日子时用（shell/season.js）。只列南半球的，表里没有的一律算北半球。
//
// 南北照时区数据库 zone.tab 第二列的纬度，热带也按纬度分（内罗毕在南，新加坡在北）。
// 浏览器报出来的可能是改过名的地方的旧名字，新旧两种都收。旧名字按那座城市的真实位置定，不能顺着时区数据库的别名找：
// 那里把钟点一样的地方并在一起，阿斯马拉（北纬 15 度）会并到内罗毕去。

const SOUTH = {
  Africa: "Blantyre Brazzaville Bujumbura Dar_es_Salaam Gaborone Harare Johannesburg Kigali Kinshasa Luanda Lubumbashi Lusaka Maputo Maseru Mbabane Nairobi Windhoek",
  America: "Araguaina Argentina/Buenos_Aires Argentina/Catamarca Argentina/Cordoba Argentina/Jujuy Argentina/La_Rioja Argentina/Mendoza Argentina/Rio_Gallegos "
    + "Argentina/Salta Argentina/San_Juan Argentina/San_Luis Argentina/Tucuman Argentina/Ushuaia Asuncion Bahia Belem Campo_Grande Coyhaique Cuiaba Eirunepe "
    + "Fortaleza Guayaquil La_Paz Lima Maceio Manaus Montevideo Noronha Porto_Velho Punta_Arenas Recife Rio_Branco Santarem Santiago Sao_Paulo "
    + "Buenos_Aires Catamarca Cordoba Jujuy Mendoza", // 这一行是旧名字
  Antarctica: "Casey Davis DumontDUrville Macquarie Mawson McMurdo Palmer Rothera Syowa Troll Vostok",
  Asia: "Dili Jakarta Jayapura Makassar Pontianak",
  Atlantic: "South_Georgia St_Helena Stanley",
  Australia: "Adelaide Brisbane Broken_Hill Darwin Eucla Hobart Lindeman Lord_Howe Melbourne Perth Sydney",
  Indian: "Antananarivo Chagos Christmas Cocos Comoro Kerguelen Mahe Mauritius Mayotte Reunion",
  Pacific: "Apia Auckland Bougainville Chatham Easter Efate Fakaofo Fiji Funafuti Galapagos Gambier Guadalcanal Kanton Marquesas Nauru Niue Norfolk Noumea "
    + "Pago_Pago Pitcairn Port_Moresby Rarotonga Tahiti Tongatapu Wallis "
    + "Enderbury", // 这一行是旧名字
};

/** 时区名（IANA，"Australia/Sydney"）在不在南半球。UTC、Etc/… 和空值都算不在。 */
export function isSouthern(tz) {
  const [, area, city] = /^([^/]+)\/(.+)$/.exec(tz || "") || [];
  return !!city && Object.hasOwn(SOUTH, area) && SOUTH[area].split(" ").includes(city);
}
