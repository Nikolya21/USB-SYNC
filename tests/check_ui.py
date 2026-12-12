"""Запускайте из корня проекта. Wails эмулируется в памяти без доступа к USB."""

from pathlib import Path
from playwright.sync_api import sync_playwright
import os
with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv('CHROMIUM'), headless=True)
    p = browser.new_page(viewport=dict(width=900, height=600))
    p.set_default_timeout(3500)
    errors = []
    p.on('pageerror', lambda e: errors.append(str(e)))
    p.add_init_script(r"""window.calls = [];window.discarded=[];
      window.runtime = {EventsOn: (name, f) => {if (name === 'usb:auth_status') window.changeUSB = f; }};
      window.auth={connected:true,status:'authorized',drive_root:'E:\\',pc_model:'Lenovo Legion',registered_pcs:[{model:'Lenovo Legion',is_current:true,folder_path:'C:\\Projects\\Physics'}]};
      window.folder = {locked:true,local_path:'C:\\Projects\\Physics',usb_folder_path:'E:\\.usb_sync_data'};
      window.preview={base_revision:1,remote_revision:2,metadata_only:false,plan_id:"1234",bytes:16902,deletes:2,publish:true,
      plan:{operations:[{action:"upload",path:"docs/отчёт.docx"},{action:"download",path:"измерения.xlsx"},{action:"delete_local",path:"docs/черновик.txt"},{action:"delete_remote",path:"копии/old.csv"}],conflicts:[]}};
      window.go = {main:{App:{
        GetUSBAuthState:async()=>window.auth,
        GetFolderLinkInfo:async()=>window.folder,
        PrepareSync:async()=>preview,
        DiscardSync:async(id)=>discarded.push(id),
        ApplySync:async(id,del)=>{calls.push([id,del]);return {operations:4,revision:3,bytes:16902}}
      }}};""")
    p.goto(Path('frontend/dist/index.html').resolve().as_uri())
    l = p.locator
    p.wait_for_selector('#previewBtn')
    assert l('#pushDataBtn, #pullDataBtn').count() == 0
    p.click('#previewBtn')
    p.wait_for_selector('#confirmRow')
    assert l('#applyBtn').is_disabled()
    assert l('#previewGroups li').count() == 4
    p.keyboard.press('Escape')
    p.wait_for_function('discarded.length===1 && calls.length===0')
    p.click('#previewBtn')
    p.check('#confirmDeletes')
    assert l('#applyBtn').is_enabled()
    p.click('#applyBtn')
    p.wait_for_selector('#statusBox')
    assert p.evaluate('calls') == [['1234', True]]
    print('OK mixed plan, no direct action, confirmation, discard and apply')
    p.evaluate('preview={base_revision:4,remote_revision:7,plan:{conflicts:[{path:"file",kind:"both_modified"}],operations:[]}}')
    p.click('#previewBtn')
    assert l('#applyBtn').is_hidden() and l('#confirmRow').is_hidden()
    assert 'Конфликт' in l('#previewGroups').inner_text()
    p.click('#closePreview')
    p.evaluate('preview.plan.conflicts=[]')
    p.click('#previewBtn')
    assert l('#applyBtn').is_hidden() and 'Изменений нет' in l('#previewMessage').inner_text()
    p.click('#closePreview')
    print('OK conflict and no change')
    p.evaluate('Object.assign(preview,{plan_id:"seed",publish:true,metadata_only:true,bytes:496,deletes:0,plan:{operations:[{action:"upload",path:"readme.md"}],conflicts:[]}})')
    p.click('#previewBtn')
    assert l('#applyBtn').inner_text() == 'Создать копию' and l('#applyBtn').is_enabled()
    p.evaluate("() => { window.go.main.App.ApplySync=async()=>{throw 'Новый план требуется'} }")
    p.click('#applyBtn')
    assert 'Новый план' in l('#previewMessage').inner_text() and l('#applyBtn').is_hidden()
    p.click('#closePreview')
    print('OK metadata-only and stale plan')
    p.evaluate('() => { window.go.main.App.PrepareSync=()=>new Promise(r=>window.resolveLate=r) }')
    p.click('#previewBtn')
    p.evaluate("changeUSB({connected:false,status:'disconnected'});resolveLate(preview)")
    p.wait_for_function("discarded.includes('seed')")
    assert l('#syncPreview').is_hidden() and l('#previewBtn').is_hidden()
    p.evaluate("() => {window.go.main.App.RecoverSync=async()=>{folder.recovery=false};folder.recovery=true;return changeUSB(auth)}")
    p.wait_for_selector('#recoverBtn')
    assert l('#previewBtn').is_hidden()
    p.click('#recoverBtn')
    p.wait_for_selector('#previewBtn')
    assert "Восстановление завершено" in l('#statusBox').inner_text()
    p.evaluate("() => {folder.blocked='Подключите исходный накопитель';return changeUSB(auth)}")
    assert l('#recoverBtn').is_hidden() and l('#previewBtn').is_hidden()
    assert "Подключите" in l('#folderNotice').inner_text()
    print('OK recovery and blocked folder')
    p.evaluate("""() => {
      Object.assign(folder, {first_download:true,blocked:""});
      window.go.main.App.PrepareSync=async()=>({first_download:true,plan_id:"fetch",
        base_revision:0,remote_revision:4,bytes:0,deletes:0,directories:["docs"],
        plan:{conflicts:[],operations:[{action:"download",path:"docs"}]}});
      return changeUSB(auth)
    }""")
    p.click('#previewBtn')
    assert l('#applyBtn').inner_text()=='Получить файлы'
    assert l('#previewGroups li').inner_text()=='docs/'
    assert 'Без записи на USB' in l('#previewHint').inner_text()
    p.click('#closePreview')
    p.evaluate("changeUSB({connected:true,status:'uninitialized',drive_root:'F'})")
    p.wait_for_selector('#newPasswordInput')
    p.fill('#newPasswordInput','one')
    p.fill('#confirmPasswordInput','two')
    p.click('#setupPasswordForm button')
    assert 'не совпадают' in l('#setupError').inner_text()
    p.evaluate("changeUSB({connected:true,status:'password_required',drive_root:'G'})")
    assert l('#newPasswordInput').input_value()==''
    p.wait_for_selector('#unlockPasswordInput')
    p.evaluate("changeUSB({connected:true,status:'error',error:'Несколько USB'})")
    assert 'Несколько USB' in l('#wrongPasswordText').inner_text()
    assert l('#authorizedVaultCard').is_hidden()
    print('OK directories, first download, password reset and device swap')
    assert not errors, errors
    print('OK disconnect before prepare returns')
    browser.close()
