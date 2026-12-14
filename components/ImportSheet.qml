import QtQuick
import qs.Commons
import qs.Commons as Commons
import qs.Ui
import "../i18n"

// What a bank export would add, before anything is written: the accounts it
// would open, what is new, what pairs with a row already in the ledger, what
// to check and what is left out. Enter imports; the bank is told from the
// file. Rows imported before are recognised and left alone.
Overlay {
  id: card
  property var app: null
  // The export, as an absolute path or one starting ~/.
  property string path: ""

  signal closed()
  // After a commit, with how many new rows are uncategorised.
  signal imported(int uncategorised)

  readonly property color fg: app ? app.foreground : Commons.Color.foreground
  readonly property color dim: app ? app.dim : Commons.Color.foreground
  readonly property color dimmer: app ? app.dimmer : Commons.Color.foreground
  readonly property color accent: app ? app.accent : Commons.Color.accent
  readonly property color edge: app ? app.cardBorder : Style.normalBorderColor
  readonly property string ff: app ? app.fontFamily : Style.font.family

  readonly property bool formFocused: false

  property var preview: null
  property string problem: ""
  property bool busy: false

  readonly property var newRows: card.preview && card.preview.new ? card.preview.new.slice().sort(function (a, b) {
    return String(a.date) < String(b.date) ? -1 : String(a.date) > String(b.date) ? 1 : 0
  }) : []
  readonly property var paired: card.preview && card.preview.paired ? card.preview.paired : []
  readonly property var newAccounts: card.preview && card.preview.newAccounts ? card.preview.newAccounts : []
  readonly property var notes: {
    if (!card.preview) return []
    var out = []
    var add = function (list, heading) {
      (list || []).forEach(function (n) {
        out.push({ heading: heading, text: (Number(n.line) > 0 ? I18n.tf("import.line", [String(n.line)]) + " " : "") + String(n.reason) })
      })
    }
    add(card.preview.flagged, I18n.t("import.Check"))
    add(card.preview.skipped, I18n.t("import.Skipped"))
    return out
  }
  readonly property int changes: card.newRows.length + card.paired.length

  implicitHeight: col.implicitHeight + Style.space(32)

  function focusFirst() { card.forceActiveFocus() }
  function money(minor) { return card.app ? card.app.fmt(minor, card.app.rateReference) : String(minor) }
  function fileName() { var p = String(card.path); return p.slice(p.lastIndexOf("/") + 1) }
  function bankName() {
    switch (card.preview ? String(card.preview.source) : "") {
    case "revolut": return I18n.t("import.bankRevolut")
    case "paypal": return I18n.t("import.bankPayPal")
    }
    return ""
  }

  function load() {
    if (!card.app || card.path === "") return
    card.busy = true
    card.app.query(["import", card.path, "-dry-run"], function (data, err) {
      card.busy = false
      if (err) { card.problem = err; card.preview = null; return }
      card.problem = ""
      card.preview = data
    })
  }
  onPathChanged: card.load()

  function commit() {
    if (card.busy || !card.preview || card.changes === 0) return
    card.busy = true
    card.app.query(["import", card.path, "-yes"], function (data, err) {
      card.busy = false
      if (err) { card.problem = err; return }
      var made = data && data.new ? data.new.length : 0
      var pairedNow = data && data.paired ? data.paired.length : 0
      card.app.showToast(I18n.tf("import.toast.imported", [String(made), String(pairedNow)]))
      card.app.refresh()
      card.app.changed()
      card.imported(data ? Number(data.uncategorised) || 0 : 0)
    })
  }

  function handleKey(e) {
    switch (e.key) {
    case Qt.Key_Escape:
      card.closed()
      return true
    case Qt.Key_Return: case Qt.Key_Enter:
      card.commit()
      return true
    case Qt.Key_J: case Qt.Key_Down:
      rowsList.flick(0, -Style.space(600))
      return true
    case Qt.Key_K: case Qt.Key_Up:
      rowsList.flick(0, Style.space(600))
      return true
    }
    return false
  }

  component Label: Text {
    color: card.dimmer
    font.family: card.ff
    font.pixelSize: Style.font.caption
    font.letterSpacing: 1
  }
  component Note: Text {
    color: card.dim
    font.family: card.ff
    font.pixelSize: Style.font.caption
    wrapMode: Text.WordWrap
  }
  component Figure: Column {
    property string caption: ""
    property string value: ""
    property color tint: card.fg
    spacing: Style.space(2)
    Label { text: parent.caption }
    Text {
      text: parent.value
      color: parent.tint
      font.family: card.ff
      font.pixelSize: Style.font.body
    }
  }

  Column {
    id: col
    anchors.left: parent.left
    anchors.right: parent.right
    anchors.top: parent.top
    anchors.margins: Style.space(16)
    spacing: Style.space(10)

    Text {
      text: card.bankName() !== "" ? I18n.tf("import.titleBank", [card.bankName()]) : I18n.t("import.title")
      color: card.fg
      font.family: card.ff
      font.pixelSize: Style.font.title
    }
    Note {
      width: parent.width
      text: card.fileName()
      elide: Text.ElideMiddle
      wrapMode: Text.NoWrap
    }
    Note {
      width: parent.width
      visible: card.busy
      text: I18n.t("import.reading")
    }
    Note {
      width: parent.width
      visible: card.problem !== ""
      color: card.app ? card.app.expense : card.fg
      text: card.problem
    }

    // The counts.
    Rectangle {
      width: parent.width
      visible: !!card.preview
      height: figures.implicitHeight + Style.space(16)
      radius: Style.cornerRadius
      color: "transparent"
      border.width: Style.normalBorderWidth
      border.color: card.edge
      Row {
        id: figures
        anchors.left: parent.left
        anchors.right: parent.right
        anchors.verticalCenter: parent.verticalCenter
        anchors.margins: Style.space(10)
        spacing: Style.space(10)
        readonly property real cellW: (width - spacing * 3) / 4
        Figure { width: parent.cellW; caption: I18n.t("import.New"); value: String(card.newRows.length) }
        Figure { width: parent.cellW; caption: I18n.t("import.Paired"); value: String(card.paired.length) }
        Figure { width: parent.cellW; caption: I18n.t("import.AlreadyIn"); value: card.preview ? String(card.preview.duplicates) : ""; tint: card.dim }
        Figure {
          width: parent.cellW
          caption: I18n.t("import.Uncategorised")
          value: card.preview ? String(card.preview.uncategorised) : ""
          tint: card.preview && Number(card.preview.uncategorised) > 0 ? card.accent : card.dim
        }
      }
    }

    // Accounts the import would open.
    Column {
      width: parent.width
      spacing: Style.space(4)
      visible: card.newAccounts.length > 0
      Label { text: I18n.t("import.NewAccounts") }
      Repeater {
        model: card.newAccounts
        delegate: Note {
          required property var modelData
          width: parent.width
          color: card.fg
          text: I18n.tf("import.opensAt", [String(modelData.name), card.app ? card.app.fmt(modelData.openingBalance, modelData.currency) : "", String(modelData.openingDate)])
        }
      }
    }

    // Halves of rows already in the ledger.
    Column {
      width: parent.width
      spacing: Style.space(4)
      visible: card.paired.length > 0
      Label { text: I18n.t("import.PairedHeading") }
      Repeater {
        model: card.paired.slice(0, 6)
        delegate: Note {
          required property var modelData
          width: parent.width
          elide: Text.ElideRight
          wrapMode: Text.NoWrap
          text: String(modelData.date) + "   " + card.money(-modelData.amount) + "   "
            + (modelData.match === "card-topup"
               ? I18n.tf("import.pairTopUp", [String(modelData.counterAccount), String(modelData.pairedWith)])
               : I18n.tf("import.pairCard", [String(modelData.account), String(modelData.description || "")]))
        }
      }
      Note { visible: card.paired.length > 6; text: I18n.tf("import.andMore", [String(card.paired.length - 6)]) }
    }

    // What to look at, and what was left out.
    Column {
      width: parent.width
      spacing: Style.space(4)
      visible: card.notes.length > 0
      Repeater {
        model: card.notes
        delegate: Note {
          required property var modelData
          width: parent.width
          text: modelData.heading + ": " + modelData.text
        }
      }
    }

    // Every new row, by date.
    Label { visible: card.newRows.length > 0; text: I18n.t("import.NewRows") }
    ListView {
      id: rowsList
      width: parent.width
      height: Math.min(Style.space(260), contentHeight)
      visible: card.newRows.length > 0
      clip: true
      interactive: contentHeight > height
      boundsBehavior: Flickable.StopAtBounds
      model: card.newRows
      delegate: Item {
        id: row
        required property var modelData
        width: ListView.view.width
        height: Style.space(22)
        readonly property bool transfer: String(modelData.kind) === "transfer"
        Row {
          anchors.fill: parent
          anchors.leftMargin: Style.space(4)
          anchors.rightMargin: Style.space(4)
          spacing: Style.space(8)
          readonly property real dateW: Style.space(76)
          readonly property real moneyW: Style.space(90)
          readonly property real catW: Style.space(150)
          readonly property real accountW: Style.space(120)
          Text {
            width: parent.dateW
            anchors.verticalCenter: parent.verticalCenter
            text: String(row.modelData.date)
            color: card.dimmer
            font.family: card.ff
            font.pixelSize: Style.font.bodySmall
          }
          Text {
            width: parent.accountW
            anchors.verticalCenter: parent.verticalCenter
            text: String(row.modelData.account)
            color: card.dim
            font.family: card.ff
            font.pixelSize: Style.font.bodySmall
            elide: Text.ElideRight
          }
          Text {
            width: parent.width - parent.dateW - parent.accountW - parent.moneyW - parent.catW - parent.spacing * 4
            anchors.verticalCenter: parent.verticalCenter
            text: row.transfer ? "→ " + String(row.modelData.counterAccount) : String(row.modelData.payee || row.modelData.description || "")
            color: card.fg
            font.family: card.ff
            font.pixelSize: Style.font.bodySmall
            elide: Text.ElideRight
          }
          Text {
            width: parent.moneyW
            horizontalAlignment: Text.AlignRight
            anchors.verticalCenter: parent.verticalCenter
            text: card.money(row.modelData.amount)
            color: row.transfer ? card.dim
              : Number(row.modelData.amount) < 0 ? (card.app ? card.app.expense : card.fg)
              : (card.app ? card.app.income : card.fg)
            font.family: card.ff
            font.pixelSize: Style.font.bodySmall
          }
          Text {
            width: parent.catW
            anchors.verticalCenter: parent.verticalCenter
            text: row.transfer ? I18n.t("import.transfer") : (row.modelData.category ? String(row.modelData.category) : "—")
            color: card.dimmer
            font.family: card.ff
            font.pixelSize: Style.font.bodySmall
            elide: Text.ElideRight
          }
        }
      }
    }

    Note {
      width: parent.width
      visible: !!card.preview && card.changes === 0
      color: card.fg
      text: I18n.t("import.nothingNew")
    }

    Row {
      spacing: Style.space(8)
      Button {
        text: I18n.tf("import.Import", [String(card.newRows.length), "Enter"])
        visible: card.changes > 0
        foreground: card.busy ? card.dimmer : card.fg
        accent: card.accent
        fontFamily: card.ff
        fontSize: Style.font.bodySmall
        bordered: true
        onClicked: card.commit()
      }
      Button {
        text: I18n.tf("import.Cancel", ["Esc"])
        foreground: card.dim
        accent: card.accent
        fontFamily: card.ff
        fontSize: Style.font.bodySmall
        bordered: true
        onClicked: card.closed()
      }
    }
    Note {
      width: parent.width
      text: I18n.t("import.legend")
    }
  }
}
