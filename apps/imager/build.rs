use cxx_qt_build::{CxxQtBuilder, QmlModule};

fn main() {
    CxxQtBuilder::new_qml_module(
        QmlModule::new("WhiteRose.Imager").qml_files(["qml/Main.qml", "qml/Action.qml"]),
    )
    .qrc("imager.qrc")
    .qt_module("Quick")
    .files(["src/core.rs"])
    .build();
}
