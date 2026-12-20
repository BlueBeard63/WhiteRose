//! WhiteRose Files: `whiterose-files [FOLDER...]`, or `whiterose-files
//! --find …` to search from a terminal (cli.rs).

extern crate whiterose_kit;

mod apps;
mod archive;
mod bulk_rename;
mod choose;
mod cleanup;
mod cli;
mod cloudremotes;
mod cloudsync;
mod compare;
mod containers;
mod core;
mod diff;
mod finder;
mod git;
mod hash;
mod indexer;
mod jobs;
mod journal;
mod json_view;
mod jump;
mod launch;
mod listing;
mod log;
mod looks;
mod markdown;
mod ops;
mod places;
mod prefs;
mod projects;
mod recent;
mod remotecopy;
mod run;
#[cfg(test)]
#[path = "../../scratch.rs"]
mod scratch;
mod search;
mod secure;
mod session;
mod shares;
mod shelf;
mod tags;
mod trash;
mod views;
mod workers;
mod workspaces;

use cxx_qt_lib::{QGuiApplication, QQmlApplicationEngine, QString, QUrl};

fn main() {
    // From a terminal: search, print, and done (no window).
    let args: Vec<String> = std::env::args().skip(1).collect();
    let mut picker_socket = None;
    match args.first().map(String::as_str) {
        Some("--find") => std::process::exit(cli::main(
            &args[1..],
            &mut std::io::stdout().lock(),
            &mut std::io::stderr(),
        )),
        // A picker (choose.rs): bad options are said before any window.
        Some("--choose") => match choose::parse(&args[1..]) {
            Ok(c) => picker_socket = choose::register_parent(&c.parent),
            Err(e) => {
                eprintln!("whiterose-files --choose: {e}");
                std::process::exit(2);
            }
        },
        // The search index, made in the background (indexer.rs).
        Some("--index") => std::process::exit(indexer::main()),
        Some("--help") | Some("-h") => {
            println!(
                "whiterose-files [FOLDER…]   open folders in Files\nwhiterose-files --index      make the search index again (in the background)\nwhiterose-files --choose [--folder | --save NAME] [--multiple] [--in DIR] [--title TEXT] [--filter \"NAME:PATTERNS\"]… [--json]\n                             pick files (prints their paths; exit 1 if cancelled)\n{}",
                cli::HELP
            );
            return;
        }
        _ => {}
    }
    // Keep placement registered until the compositor sees this process's window.
    let _placement = picker_socket;
    let mut app = QGuiApplication::new();
    if let Some(mut a) = app.as_mut() {
        let id = if args.first().is_some_and(|a| a == "--choose") {
            "whiterose-files-picker"
        } else {
            "whiterose-files"
        };
        // Qt Wayland uses the desktop file name for xdg_toplevel.app_id.
        // Setting only the application name still identifies both as Files.
        QGuiApplication::set_desktop_file_name(&QString::from(id));
        a.as_mut().set_application_name(&QString::from(id));
        a.as_mut()
            .set_application_display_name(&QString::from("Files"));
    }
    let mut engine = QQmlApplicationEngine::new();
    if let Some(e) = engine.as_mut() {
        e.load(&QUrl::from("qrc:/qt/qml/WhiteRose/Files/qml/Main.qml"));
    }
    if let Some(a) = app.as_mut() {
        std::process::exit(a.exec());
    }
}
