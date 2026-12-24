package tui

import (
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/ui"
)

type bookDialog = bookdialog.BookDialogPresenter
type BookDialogKind = bookdialog.BookDialogKind
type OpenList = ui.OpenList

const OpenView = bookdialog.OpenView
const BookDialogMinWidth = bookdialog.BookDialogMinWidth
const BookDialogMinHeight = bookdialog.BookDialogMinHeight
const RecentBooksDialog = bookdialog.RecentBooksDialog
const FileSystemDialog = bookdialog.FileSystemDialog
const LibraryDialog = bookdialog.LibraryDialog

var LocationFallbackTitle = bookdialog.LocationFallbackTitle
var DeleteDialogPane = ui.DeleteDialogPane

type BookFilesPresenter = bookdialog.BookFilesPresenter
