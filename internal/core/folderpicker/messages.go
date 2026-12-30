package folderpicker

import "iworkflow/internal/core/i18n"

// User-facing texts of the folder picker. They are the texts the workspace registration always showed, so every language
// keeps its wording.
var (
	msgChooseFolder          = i18n.Msg{En: "Choose folder", Es: "Elegir carpeta", Zh: "选择文件夹", De: "Ordner auswählen", Fr: "Choisir un dossier"}
	msgFolderPathPlaceholder = i18n.Msg{En: "/path/to/folder", Es: "/ruta/a/la/carpeta", Zh: "/路径/到/文件夹", De: "/pfad/zum/ordner", Fr: "/chemin/vers/le/dossier"}
	msgPath                  = i18n.Msg{En: "Path", Es: "Ruta", Zh: "路径", De: "Pfad", Fr: "Chemin"}
	msgGo                    = i18n.Msg{En: "Go", Es: "Ir", Zh: "前往", De: "Los", Fr: "Aller"}
	msgUp                    = i18n.Msg{En: "↑ Up", Es: "↑ Subir", Zh: "↑ 上一级", De: "↑ Hoch", Fr: "↑ Remonter"}
	msgUseThisFolder         = i18n.Msg{En: "Use this folder", Es: "Usar esta carpeta", Zh: "使用此文件夹", De: "Diesen Ordner verwenden", Fr: "Utiliser ce dossier"}
	msgNewFolderName         = i18n.Msg{En: "New folder name", Es: "Nombre de la nueva carpeta", Zh: "新文件夹名称", De: "Name des neuen Ordners", Fr: "Nom du nouveau dossier"}
	msgNewFolderHere         = i18n.Msg{En: "New folder here", Es: "Nueva carpeta aquí", Zh: "在此新建文件夹", De: "Neuer Ordner hier", Fr: "Nouveau dossier ici"}
	msgCreate                = i18n.Msg{En: "Create", Es: "Crear", Zh: "创建", De: "Erstellen", Fr: "Créer"}
	msgFilterFolders         = i18n.Msg{En: "Filter folders…", Es: "Filtrar carpetas…", Zh: "筛选文件夹…", De: "Ordner filtern…", Fr: "Filtrer les dossiers…"}
	msgFilterFoldersLabel    = i18n.Msg{En: "Filter folders", Es: "Filtrar carpetas", Zh: "筛选文件夹", De: "Ordner filtern", Fr: "Filtrer les dossiers"}
	msgNoSubfolders          = i18n.Msg{En: "No subfolders", Es: "Sin subcarpetas", Zh: "没有子文件夹", De: "Keine Unterordner", Fr: "Aucun sous-dossier"}
	msgFileEntry             = i18n.Msg{En: "file", Es: "fichero", Zh: "文件", De: "Datei", Fr: "fichier"}
	msgNameNotOneFolder      = i18n.Msg{En: "the folder name must be one name, without separators", Es: "el nombre de la carpeta debe ser un solo nombre, sin barras", Zh: "文件夹名称必须是单个名称，不能含分隔符", De: "Der Ordnername muss ein einzelner Name ohne Trennzeichen sein", Fr: "le nom du dossier doit être un seul nom, sans séparateur"}
)
