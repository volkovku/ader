package tui

import (
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/ui"
)

type bookDialog = bookdialog.BookDialogPresenter
type BookTab = bookdialog.BookTab
type OpenList = ui.OpenList

const OpenView = bookdialog.OpenView
const BookDialogMinWidth = bookdialog.BookDialogMinWidth
const BookDialogMinHeight = bookdialog.BookDialogMinHeight
const RecentsTab = bookdialog.RecentsTab
const FilesTab = bookdialog.FilesTab
const LibrariesTab = bookdialog.LibrariesTab

var LocationFallbackTitle = bookdialog.LocationFallbackTitle
var DeleteDialogPane = ui.DeleteDialogPane

type BookFilesPresenter = bookdialog.BookFilesPresenter
