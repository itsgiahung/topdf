package rtfdocx

// starKeep are the destinations that keep their \* mark: everything else after a
// \* is a private note for another program and is dropped whole.
var starKeep = map[string]bool{
	"fldinst": true, "footnote": true, "fldrslt": true, "shppict": true, "nesttableprops": true, "shpinst": true,
}

// skipWords are groups whose content never shows on the page, or shows somewhere
// we do not draw.
var skipWords = map[string]bool{
	"annotation": true, "atnauthor": true, "atndate": true, "atnicn": true,
	"atnid": true, "atnparent": true, "atnref": true, "atntime": true,
	"atrfend": true, "atrfstart": true, "author": true, "blipuid": true,
	"bkmkend": true, "bkmkstart": true, "blob": true, "category": true,
	"colorschememapping": true, "comment": true, "company": true, "creatim": true,
	"datastore": true, "doccomm": true, "docvar": true, "do": true,
	"filetbl": true, "file": true, "files": true, "filet": true, "fldtype": true,
	"fontemb": true, "fontfile": true, "formfield": true, "ftncn": true,
	"ftnsep": true, "ftnsepc": true, "generator": true, "hl": true, "hlfr": true,
	"hlinkbase": true, "hlloc": true, "hlsrc": true, "info": true, "keycode": true,
	"keywords": true, "latentstyles": true, "lchars": true, "list": true,
	"listlevel": true, "listname": true, "listoverride": true,
	"listoverridetable": true, "listpicture": true, "listtable": true,
	"listtemplate": true, "manager": true, "mmath": true, "mo": true,
	"nonesttables": true, "nonshppict": true, "objalias": true, "objclass": true, "objdata": true,
	"objname": true, "objtime": true, "operator": true,
	"panose": true, "passwordhash": true, "pgdsctbl": true, "picprop": true,
	"pn": true, "pnseclvl": true, "private": true, "propname": true,
	"proptype": true, "protus": true, "pwd": true, "revtbl": true,
	"rsidtbl": true, "rxe": true, "sp": true, "staticval": true,
	"subject": true, "template": true, "themedata": true, "title": true,
	"ud": true, "userprops": true, "wgrffmtfilter": true,
	"xmlnstbl": true, "xe": true, "tc": true, "doobj": true, "objemb": true,
	"objlink": true, "objupdate": true, "datafield": true, "falt": true,
	"pgp": true, "background": true, "shptxtdesc": true,
}
