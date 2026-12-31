@echo off
setlocal
set "PYTHONUTF8=1"
set "PYTHONPATH="
set "PYTHONHOME="
set "QT_PLUGIN_PATH="
set "QT_QPA_PLATFORM_PLUGIN_PATH="
pushd "%~dp0" || exit /b 1
set "UV_PROJECT_ENVIRONMENT=%CD%\.venv-win-build"
set "PY=%UV_PROJECT_ENVIRONMENT%\Scripts\python.exe"
where uv >nul 2>nul || (echo Please install uv first. & goto fail)
uv sync --python 3.14.6 --locked || goto fail
uv pip install --python "%PY%" -r packaging_win\requirements.txt || goto fail
"%PY%" -c "import platform,sys; sys.exit(0 if platform.machine().lower() in ('amd64','x86_64') and sys.maxsize > 2**32 else 1)" || (echo Requires Windows x64 and 64-bit Python. & goto fail)
rem Keep unrelated Qt, ICU and compiler DLLs on the developer PATH out of the bundle.
set "PATH=%UV_PROJECT_ENVIRONMENT%\Scripts;%SystemRoot%\System32;%SystemRoot%;%SystemRoot%\System32\Wbem"
echo [1/3] Checking Qt in the isolated build environment...
"%PY%" -c "from PySide6 import QtCore, QtGui, QtWidgets; import shiboken6, PySide6; print('Qt', QtCore.qVersion(), 'PySide6', PySide6.__version__, 'shiboken6', shiboken6.__version__)" || goto fail
"%PY%" -m unittest discover -q || goto fail
"%PY%" -m ui_compare.desktop --self-test || goto fail
echo [2/3] Building UICompare.exe...
"%PY%" -m PyInstaller --clean --noconfirm --onefile --windowed --noupx ^
  --name UICompare --paths . ^
  --add-data "ui_compare\discover.js:ui_compare" ^
  --add-data "ui_compare\dialog.js:ui_compare" ^
  --add-data "ui_compare\picker.js:ui_compare" ^
  --add-data "ui_compare\time_ranges.js:ui_compare" ^
  --add-binary "%UV_PROJECT_ENVIRONMENT%\Lib\site-packages\playwright\driver\node.exe:playwright/driver" ^
  --collect-data playwright packaging_win\entry.py || goto fail
echo [3/3] Checking the packaged EXE. For import errors see "%LOCALAPPDATA%\UICompare\startup-error.log"
"%PY%" -c "import subprocess; subprocess.run([r'dist\UICompare.exe','--self-test'],timeout=150,check=True)" || goto fail
echo Verified: "%CD%\dist\UICompare.exe"
popd
exit /b 0
:fail
echo Build or self-test failed. Do not distribute unverified output.
popd
exit /b 1
