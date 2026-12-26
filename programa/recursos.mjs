// Pone el icono, la versión y el manifiesto a ByCine.exe:
//   npm i resedit pe-library && node recursos.mjs entrada.exe salida.exe
import * as fs from 'node:fs';
import * as R from 'resedit';
import * as PE from 'pe-library';
const exe = PE.NtExecutable.from(fs.readFileSync(process.argv[2])), res = PE.NtExecutableResource.from(exe);
const ico = R.Data.IconFile.from(fs.readFileSync(new URL('./icono.ico', import.meta.url)));
R.Resource.IconGroupEntry.replaceIconsForResource(res.entries, 1, 3082, ico.icons.map(i => i.data));
const v = R.Resource.VersionInfo.createEmpty(); v.setFileVersion(0, 4, 0, 0, 3082); v.setProductVersion(0, 4, 0, 0, 3082);
v.setStringValues({ lang: 3082, codepage: 1200 }, { ProductName: 'ByCine', FileDescription: 'ByCine', CompanyName: 'byalvaro__', LegalCopyright: 'Hecho por @byalvaro__', OriginalFilename: 'ByCine.exe', InternalName: 'ByCine' });
v.outputToResourceEntries(res.entries);
const man = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0"><trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security></trustInfo><compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility><application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings><dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness><longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware></windowsSettings></application></assembly>`;
res.entries.push({ type: 24, id: 1, lang: 1033, codepage: 1200, bin: new TextEncoder().encode(man).buffer });
res.outputResource(exe);
fs.writeFileSync(process.argv[3], Buffer.from(exe.generate()));
console.log('listo', process.argv[3]);
