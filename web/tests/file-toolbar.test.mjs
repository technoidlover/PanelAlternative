import test from 'node:test';
import assert from 'node:assert/strict';
import esbuild from 'esbuild';
import {fileURLToPath,pathToFileURL} from 'node:url';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import {randomUUID} from 'node:crypto';
const output=path.join(os.tmpdir(),'hn-file-toolbar-'+randomUUID()+'.cjs');
await esbuild.build({stdin:{contents:`import React from 'react';import {renderToStaticMarkup} from 'react-dom/server';import {FileToolbar} from './src/components/FileWorkspace';export const render=props=>renderToStaticMarkup(React.createElement(FileToolbar,props));`,resolveDir:fileURLToPath(new URL('..',import.meta.url))},bundle:true,platform:'node',format:'cjs',loader:{'.css':'empty'},outfile:output});
const {render}=await import(pathToFileURL(output).href);
test.after(()=>fs.unlinkSync(output));
const entry={name:'file.txt',path:'file.txt',type:'file',size:10,version:'a'.repeat(64),mode:'0644'};
const props={selected:entry,disabled:false,writeDisabled:false,canWrite:true,onOpen(){},onDownload(){},onDelete(){},onOrganize(){},onPermissions(){},onCreate(){},onUpload(){},onRefresh(){}};
const button=(html,label)=>html.match(/<button\b[^>]*>[\s\S]*?<\/button>/g)?.find(item=>item.endsWith(label+'</button>'));
test('read-only toolbar exposes viewing/download but no write operations or unavailable vendor actions',()=>{
 const html=render({...props,canWrite:false});
 for(const label of ['Sao chép','Di chuyển','Đổi tên','Xóa vĩnh viễn','Tải lên','Quyền truy cập'])assert.equal(html.includes(label),false);
 assert.ok(html.includes('Tải xuống'));assert.ok(html.includes('Xem'));
 for(const label of ['Nén','Giải nén','Thùng rác','Permissions'])assert.equal(html.includes(label),false);
});
test('toolbar gates no-selection, blocked items, busy writes and oversized copy without blocking large-file rename',()=>{
 for(const selected of [null,{...entry,type:'blocked'}]){
  const html=render({...props,selected});
  for(const label of ['Sao chép','Di chuyển','Đổi tên','Quyền truy cập'])assert.match(button(html,label),/disabled/);
 }
 const busy=render({...props,writeDisabled:true});
 for(const label of ['Sao chép','Di chuyển','Đổi tên','Tải lên'])assert.match(button(busy,label),/disabled/);
 const large=render({...props,selected:{...entry,size:9*1048576}});
 assert.match(button(large,'Sao chép'),/disabled/);assert.match(button(large,'Tải xuống'),/disabled/);
 assert.doesNotMatch(button(large,'Đổi tên'),/disabled/);assert.doesNotMatch(button(large,'Di chuyển'),/disabled/);
});
test('read-only ZIP inspection remains available while compression/extraction require write permissions',()=>{
 const input={...props,onArchive(){},selected:{...entry,name:'archive.zip'}};
 const read=render({...input,canWrite:false});
 assert.doesNotMatch(read,/Nén ZIP|Giải nén ZIP/);assert.doesNotMatch(button(read,'Xem ZIP'),/disabled/);
 const busy=render({...input,writeDisabled:true});assert.match(button(busy,'Nén ZIP'),/disabled/);assert.match(button(busy,'Giải nén ZIP'),/disabled/);
 const file=render({...input,selected:entry});assert.match(button(file,'Giải nén ZIP'),/disabled/);
});
test('multi-selection enables compression while every single-item operation remains disabled',()=>{
 const html=render({...props,selected:null,onArchive(){},onCompressSelection(){},canCompressSelection:true});
 assert.doesNotMatch(button(html,'Nén ZIP'),/disabled/);
 for(const label of ['Sao chép','Di chuyển','Đổi tên','Quyền truy cập','Xóa vĩnh viễn','Tải xuống','Giải nén ZIP','Xem ZIP'])assert.match(button(html,label),/disabled/);
 const busy=render({...props,selected:null,writeDisabled:true,onArchive(){},onCompressSelection(){},canCompressSelection:true});assert.match(button(busy,'Nén ZIP'),/disabled/);
});
