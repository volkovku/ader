package tui

import (
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/libraryui/registration"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

type SourceLine = reader.SourceLine
type Line = reader.Line
type TextStyle = reader.TextStyle
type PageImage = reader.PageImage
type BookImages = reader.BookImages
type TitleRole = reader.TitleRole
type XtermRGB = ui.XtermRGB
type Alignment = ui.Alignment
type ParagraphStyle = ui.ParagraphStyle
type ChapterStyle = ui.ChapterStyle

var ReadingLines = reader.ReadingLines
var ReadImageSizes = reader.ReadImageSizes
var Wrap = reader.Wrap
var StyledLine = reader.StyledLine
var ImageArtRows = reader.ImageArtRows
var WriteKittyImage = reader.WriteKittyImage
var XtermPalette = ui.XtermPalette

const AuthorText = reader.AuthorText
const BookTitleText = reader.BookTitleText
const AlignCenter = ui.AlignCenter
const AlignRight = ui.AlignRight
const AlignJustify = ui.AlignJustify

var Xterm = ui.Xterm
var AnsiText = ui.AnsiText

type FileEntry = bookdialog.FileEntry
type LibraryAddDialog = bookdialog.LibraryAddDialog

var DirectoryEntries = bookdialog.DirectoryEntries
var DisplayOpenText = bookdialog.DisplayOpenText
var LibraryLabel = bookdialog.LibraryLabel
var LibraryDisplayText = registration.LibraryDisplayText

type RecentsPresenter = bookdialog.BookRecentsPresenter
type LibrariesPresenter = bookdialog.BookLibrariesPresenter

var DrawLibraryResultsPane = libraryui.DrawLibraryResultsPane
var DrawLibraryResultsScrollbar = libraryui.DrawLibraryResultsScrollbar
var DrawLibrarySearchGuide = libraryui.DrawLibrarySearchGuide

type LibraryBookDestination = libraryui.LibraryBookDestination
type LibraryBookMenu = libraryui.LibraryBookMenuPresenter

const LibraryBookMinBodyWidth = libraryui.LibraryBookMinBodyWidth
const LibraryBookNoRatingColor = libraryui.LibraryBookNoRatingColor
const LibraryBookPrefixWidth = libraryui.LibraryBookPrefixWidth

var LibraryDisplayRow = libraryui.LibraryDisplayRow

type LibraryGroupView = libraryui.LibraryGroupPresenter
type LibraryLabelCluster = libraryui.LibraryLabelCluster

var LibraryLabelDisplayRunes = libraryui.LibraryLabelDisplayRunes

type LibraryLoading = libraryui.LibraryLoading

const LibraryLoadingFrames = libraryui.LibraryLoadingFrames

var LibraryLoadingLine = libraryui.LibraryLoadingLine
var LibraryMatchedBookRow = libraryui.LibraryMatchedBookRow
var LibraryResultLabel = libraryui.LibraryResultLabel

type LibraryResultScroll = libraryui.LibraryResultScroll

var LibraryResultsTitle = libraryui.LibraryResultsTitle

type LibraryScreenSource = libraryui.LibraryScreenSource

const LibrarySearchAll = libraryui.LibrarySearchAll
const LibrarySearchAuthors = libraryui.LibrarySearchAuthors

type LibrarySearchMode = libraryui.LibrarySearchMode
type LibrarySearchResult = libraryui.LibrarySearchResult

const LibrarySearchSeries = libraryui.LibrarySearchSeries
const LibrarySearchTitles = libraryui.LibrarySearchTitles

type LibrarySortMenu = libraryui.LibrarySortPresenter

var NewLibraryBookMenu = libraryui.NewLibraryBookMenu
var SearchLibrary = libraryui.SearchLibrary
