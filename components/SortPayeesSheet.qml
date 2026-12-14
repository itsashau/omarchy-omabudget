import QtQuick
import qs.Commons
import qs.Commons as Commons
import qs.Ui
import "../i18n"

// Sort what is left uncategorised, one payee at a time rather than one row at
// a time. Choosing a payee's category makes it the payee's default, which
// later imports follow, and books every uncategorised row of the payee going
// that way to it. Opened after an import, and from Manage › Payees.
Overlay {
  id: card
  property var app: null

  signal closed()

  readonly property color fg: app ? app.foreground : Commons.Color.foreground
  readonly property color dim: app ? app.dim : Commons.Color.foreground
  readonly property color dimmer: app ? app.dimmer : Commons.Color.foreground
  readonly property color accent: app ? app.accent : Commons.Color.accent
  readonly property color edge: app ? app.cardBorder : Style.normalBorderColor
  readonly property string ff: app ? app.fontFamily : Style.font.family

  // The picker's popup takes the keys while it is open.
  readonly property bool formFocused: picker.popupOpen || pickerFocus.activeFocus

  property var rows: []
  property int cursor: 0
  property int sortedPayees: 0
  property bool loaded: false
  // After a payee is sorted, the picker reopens for the next one, so a run
  // of choices is choose, Enter, choose, Enter.
  property bool chaining: false

  readonly property var current: card.rows.length > card.cursor ? card.rows[card.cursor] : null
  readonly property var options: (card.app ? card.app.byRecentUse(card.app.categories) : [])
    .filter(function (c) { return card.current && !c.system && !c.archived && c.kind === String(card.current.kind) })
    .map(function (c) { return { value: c.id, label: (c.parentName ? c.parentName + " / " : "") + c.name } })

  implicitHeight: col.implicitHeight + Style.space(32)

  function focusFirst() { card.forceActiveFocus() }
  function money(minor) { return card.app ? card.app.fmt(minor, card.app.rateReference) : String(minor) }

  function load() {
    if (!card.app) return
    card.app.query(["payees", "-uncategorised"], function (data, err) {
      if (err) { card.app.lastError = err; return }
      card.rows = Array.isArray(data) ? data : []
      card.loaded = true
      if (card.cursor >= card.rows.length) card.cursor = Math.max(0, card.rows.length - 1)
      if (card.chaining && card.current) Qt.callLater(card.choose)
      card.chaining = false
    })
  }
  // The loader hands the app over after the sheet is made, so load then.
  onAppChanged: card.load()

  function choose() {
    if (!card.current) return
    picker.value = ""
    picker.open()
  }
  function skip() {
    if (card.rows.length) card.cursor = (card.cursor + 1) % card.rows.length
  }

  function sortWith(categoryId) {
    var p = card.current
    if (!p || categoryId === "") return
    card.app.query(["payee", "sort", String(p.payeeId), String(categoryId)], function (data, err) {
      if (err) { card.app.lastError = err; return }
      card.sortedPayees++
      card.app.showToast(I18n.tf("sortpayees.toast.sorted", [String(p.name), data ? String(data.sorted) : "0"]))
      card.app.refresh()
      card.app.changed()
      card.chaining = true
      card.load()
    })
  }

  function handleKey(e) {
    if (picker.popupOpen) return false
    switch (e.key) {
    case Qt.Key_Escape:
      card.closed()
      return true
    case Qt.Key_J: case Qt.Key_Down:
      if (card.rows.length) card.cursor = Math.min(card.rows.length - 1, card.cursor + 1)
      return true
    case Qt.Key_K: case Qt.Key_Up:
      card.cursor = Math.max(0, card.cursor - 1)
      return true
    case Qt.Key_Tab:
      card.skip()
      return true
    case Qt.Key_Return: case Qt.Key_Enter: case Qt.Key_Space:
      card.choose()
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

  Column {
    id: col
    anchors.left: parent.left
    anchors.right: parent.right
    anchors.top: parent.top
    anchors.margins: Style.space(16)
    spacing: Style.space(10)

    Text {
      text: I18n.t("sortpayees.title")
      color: card.fg
      font.family: card.ff
      font.pixelSize: Style.font.title
    }
    Note {
      width: parent.width
      text: I18n.t("sortpayees.explain")
    }
    Note {
      width: parent.width
      visible: card.loaded
      color: card.fg
      text: card.rows.length === 0
        ? I18n.t("sortpayees.nothingLeft")
        : I18n.tf("sortpayees.leftAndSorted", [String(card.rows.length), String(card.sortedPayees)])
    }

    ListView {
      id: list
      width: parent.width
      height: Math.min(Style.space(300), contentHeight)
      visible: card.rows.length > 0
      clip: true
      interactive: contentHeight > height
      model: card.rows
      currentIndex: card.cursor
      highlightFollowsCurrentItem: true
      delegate: Rectangle {
        id: line
        required property var modelData
        required property int index
        width: ListView.view.width
        height: Style.space(26)
        radius: Style.cornerRadius
        color: index === card.cursor ? Style.selectedAccentFill : "transparent"
        Row {
          anchors.fill: parent
          anchors.leftMargin: Style.space(8)
          anchors.rightMargin: Style.space(8)
          spacing: Style.space(8)
          Text {
            width: parent.width - Style.space(70) - Style.space(110) - Style.space(8) * 2
            anchors.verticalCenter: parent.verticalCenter
            text: String(line.modelData.name || "")
            color: line.index === card.cursor ? card.fg : card.dim
            font.family: card.ff
            font.pixelSize: Style.font.bodySmall
            elide: Text.ElideRight
          }
          Text {
            width: Style.space(70)
            horizontalAlignment: Text.AlignRight
            anchors.verticalCenter: parent.verticalCenter
            text: I18n.tf("sortpayees.rows", [String(line.modelData.count)])
            color: card.dimmer
            font.family: card.ff
            font.pixelSize: Style.font.bodySmall
          }
          Text {
            width: Style.space(110)
            horizontalAlignment: Text.AlignRight
            anchors.verticalCenter: parent.verticalCenter
            text: card.money(line.modelData.total)
            color: Number(line.modelData.total) < 0
              ? (card.app ? card.app.expense : card.fg)
              : (card.app ? card.app.income : card.fg)
            font.family: card.ff
            font.pixelSize: Style.font.bodySmall
          }
        }
        MouseArea {
          anchors.fill: parent
          onClicked: { card.cursor = line.index; card.choose() }
        }
      }
    }

    Column {
      width: parent.width
      spacing: Style.space(4)
      visible: !!card.current
      Label { text: card.current ? I18n.tf("sortpayees.categoryFor", [String(card.current.name)]) : "" }
      FocusScope {
        id: pickerFocus
        width: parent.width
        height: picker.implicitHeight
        SearchableDropdown {
          id: picker
          anchors.fill: parent
          showLabel: false
          options: card.options
          placeholderText: I18n.t("quickadd.TypeToFindACategory")
          triggerLabel: I18n.t("sortpayees.chooseTrigger")
          foreground: card.fg
          accent: card.accent
          fontFamily: card.ff
          onChanged: function (v) { card.sortWith(v) }
          onPopupOpenChanged: if (!popupOpen) card.forceActiveFocus()
        }
      }
    }

    Row {
      spacing: Style.space(8)
      Button {
        text: I18n.tf("sortpayees.Choose", ["Enter"])
        visible: !!card.current
        foreground: card.fg
        accent: card.accent
        fontFamily: card.ff
        fontSize: Style.font.bodySmall
        bordered: true
        onClicked: card.choose()
      }
      Button {
        text: I18n.tf("sortpayees.Skip", ["Tab"])
        visible: card.rows.length > 1
        foreground: card.dim
        accent: card.accent
        fontFamily: card.ff
        fontSize: Style.font.bodySmall
        bordered: true
        onClicked: card.skip()
      }
      Button {
        text: I18n.tf("sortpayees.Done", ["Esc"])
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
      text: I18n.t("sortpayees.legend")
    }
  }
}
