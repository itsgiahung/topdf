// Package msxls reads the workbooks of Excel 5 to 2003 (.xls) and writes them
// as .xlsx, following Microsoft's published [MS-XLS] and [MS-ODRAW]
// descriptions.
//
// It keeps the sheets with their names and hidden state, the cells with the
// values the file has saved, fonts, number formats, alignment, borders and
// fills, column widths and row heights, merged cells, the setting up of a page
// and its print areas, pictures, charts and drawn shapes. It leaves out
// formulas, macros, data validation, comments, hyperlinks, conditional
// formats, pivot tables and embedded objects.
//
// Translated from github.com/HuiTurn/xls2xlsx (MIT).
package msxls
