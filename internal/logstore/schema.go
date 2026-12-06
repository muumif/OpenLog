package logstore

// SchemaVersion is the DBVersion of the log format.
const SchemaVersion = 7

// createStatements create a version-7 log.
var createStatements = []string{
	"create table dbinfo (infokey varchar(30), infovalue varchar(30))",
	"create table headerinfo (hdrname varchar(30), hdrvalue varchar(150))",
	"create table cwrttymsgs (msgname varchar(30), msgvalue varchar(200))",
	"create table formlayout (idform int, state bit, locx int, locy int, fontname varchar(20), fontsize int, width int, height int, flag varchar(2), titlecolor varchar(2), fixedsize int)",
	"create table formlayoutcolors (idform int, colorflagid int, colorvalue int)",
	"create table skeds(callsign varchar(20), skedtime datetime, frequency double, mode varchar(10), comments varchar(255))",
	"create table mult_plan(multnumber int, multid varchar(50), band varchar(20), mode varchar(20))",
	"create table dxc_stats(multnumber int, multid varchar(50), band varchar(20), mode varchar(20), spotscount int, lastspottime datetime)",
	`create table qsodata (
idqso integer primary key asc,
band varchar(10),
period integer,
frequency double,
mode varchar(10),
qsotime datetime,
callsign varchar(20),
sent varchar(5),
nr integer,
rcvd varchar(30),
recinfo varchar(60),
recinfo2 varchar(60),
recinfo3 varchar(60),
stn varchar(10),
originstnid varchar(30),
originidqso integer,
xqso bit,
qsotimestamp datetime,
qsoguid uniqueidentifier,
operator varchar(30),
recfileindex integer,
recfileposition integer
)`,
	`create table qsodatacalc (
idqso integer,
points integer,
mult1 varchar(30),
mult2 varchar(30),
mult3 varchar(30),
dxcc varchar(30),
cqzone varchar(5),
ituzone varchar(5),
invalidqso bit,
doubleqso bit,
multkey integer)`,
	`create table qtcdata (
idqtc integer primary key asc,
frequency double,
band varchar(20),
mode varchar(20),
datatime datetime,
callsign varchar(16),
datagroup varchar(10),
datanumber varchar(10),
qtctime varchar(6),
qtccall varchar(16),
qtcserial varchar(8),
qtcband varchar(20),
originstnid varchar(30),
originidqtc integer,
issentqtc bit)`,
}

// migrations upgrade older logs; index i upgrades from version i+1 to i+2.
var migrations = [][]string{
	{"alter table formlayout add column titlecolor varchar(2)"},
	{"alter table qsodata add column recfileindex integer", "alter table qsodata add column recfileposition integer"},
	{},
	{"alter table qsodata add column xqso bit"},
	{"alter table formlayout add column fixedsize integer"},
	{},
}

// Header keys stored in headerinfo.
const (
	HdrCallsign          = "Callsign"
	HdrAddress1          = "Address1"
	HdrAddress2          = "Address2"
	HdrAddress3          = "Address3"
	HdrAddressCity       = "AddressCity"
	HdrAddressState      = "AddressState"
	HdrAddressZip        = "AddressZip"
	HdrRequestCert       = "RequestCertificate"
	HdrEmail             = "Email"
	HdrClub              = "Club"
	HdrContestCategory   = "ContestCategory"
	HdrContestClass      = "ContestClass"
	HdrContestMode       = "ContestMode"
	HdrContestName       = "ContestName"
	HdrContestOperators  = "ContestOperators"
	HdrContestOPName     = "ContestOPName"
	HdrContestOverlay    = "ContestOverlay"
	HdrContestStation    = "ContestStation"
	HdrContestPower      = "ContestPower"
	HdrDXCCPrefix        = "DXCCPrefix"
	HdrExchange          = "Exchange"
	HdrGridSquare        = "GridSquare"
	HdrITUZone           = "ITUZone"
	HdrLiveScoreAutoSend = "LiveScoreAutoSend"
	HdrName              = "Name"
	HdrState             = "State"
	HdrWAZZone           = "WAZZone"
)

// Message keys stored in cwrttymsgs.
var MessageKeys = []string{
	"CWMessage1", "CWMessage2", "CWMessage3", "CWMessage4", "CWMessage5", "CWMessage6", "CWMessage7",
	"CWMessageINS", "CWMessagePLUS",
	"SP_CWMessage1", "SP_CWMessage2", "SP_CWMessage3", "SP_CWMessage4", "SP_CWMessage5", "SP_CWMessage6", "SP_CWMessage7",
	"SP_CWMessageINS", "SP_CWMessagePLUS",
}
