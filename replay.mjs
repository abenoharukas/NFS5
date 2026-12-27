import {x,y,smooth,start as routeStart,end as routeEnd} from './route.mjs'
import {tangent} from './drive.mjs'

// Keep wheel rotation unwrapped. At race speeds it can turn more than
// a full revolution between two samples.
const continuous=['s','offset','heading','speed','steer','roll','pitch','lean','rpm','load']
export function recording(initial){
  const frames=[{...initial}]
  let next=1
  function capture(car){
    if(car.time<next/30)return
    frames.push({...car})
    next++
  }
  function review(last){
    const samples=frames.slice()
    if(last.time>samples.at(-1).time)samples.push({...last})
    function sample(time){
      let lo=0,hi=samples.length-1
      while(hi-lo>1){
        const mid=(lo+hi)>>1
        if(samples[mid].time<=time)lo=mid
        else hi=mid
      }
      const a=samples[lo],b=samples[hi]
      if(time>=b.time)return {...b}
      const f=(time-a.time)/(b.time-a.time)
      const car={...a,time}
      for(const key of continuous)car[key]+=f*(b[key]-a[key])
      return car
    }
    return {sample,duration:last.time,shots:cut(samples)}
  }
  return {capture,review}
}

const rollingSequence=['侧前领航','侧翼跟拍','车头特写','车内']

function findSampleIndex(samples,goal){
  let lo=0,hi=samples.length-1
  while(hi-lo>1){
    const mid=(lo+hi)>>1
    if(samples[mid].time<=goal)lo=mid
    else hi=mid
  }
  return hi
}

function framePos(fr){
  return [x(fr.s)+fr.offset,y(fr.s),-fr.s]
}

function pointInFixedFrustum(camPos,look,vfovDeg,aspect,pt){
  let fx=look[0]-camPos[0],fy=look[1]-camPos[1],fz=look[2]-camPos[2]
  const fl=Math.hypot(fx,fy,fz)
  if(fl<1e-6)return false
  fx/=fl;fy/=fl;fz/=fl
  let rx=-fz,ry=0,rz=fx
  const rl=Math.hypot(rx,rz)
  if(rl<1e-6)return false
  rx/=rl;rz/=rl
  const ux=ry*fz-rz*fy,uy=rz*fx-rx*fz,uz=rx*fy-ry*fx
  const dx=pt[0]-camPos[0],dy=(pt[1]+.45)-camPos[1],dz=pt[2]-camPos[2]
  const depth=dx*fx+dy*fy+dz*fz
  if(depth<=.15)return false
  const tanV=Math.tan(vfovDeg*Math.PI/360)
  const tanH=tanV*aspect
  const nx=Math.abs((dx*rx+dy*ry+dz*rz)/(depth*tanH))
  const ny=Math.abs((dx*ux+dy*uy+dz*uz)/(depth*tanV))
  return nx<=1&&ny<=1
}

function roadHeadingAt(s){
  return Math.atan2(x(s+1.5)-x(s-1.5),3.0)
}

function sBendInfo(s){
  if((s>-2325&&s<-1995)||(s>260&&s<580))return null
  const h0=roadHeadingAt(s-170),h1=roadHeadingAt(s-78),h2=roadHeadingAt(s+14)
  const turn1=h1-h0,turn2=h2-h1
  if(turn1*turn2<0&&Math.abs(turn1)>=.14&&Math.abs(turn2)>=.14&&Math.abs(turn1-turn2)>=.38){
    return turn2>0?-1:1
  }
  return null
}

function hasClearSightline(camPos,carPos){
  const tx=carPos[0],ty=carPos[1]+.55,tz=carPos[2]
  for(let step=1;step<=6;step++){
    const u=step/7
    const px=camPos[0]+(tx-camPos[0])*u
    const py=camPos[1]+(ty-camPos[1])*u
    const pz=camPos[2]+(tz-camPos[2])*u
    const su=-pz
    const lat=px-x(su),h=py-y(su)
    if(h<.18)return false
    if(su>-2315&&su<-2005){
      if(Math.abs(lat)>4.55||h>4.15)return false
    }else if(su>300&&su<550){
      if(lat<-7.5)return false
    }else if(lat<-5.35){
      return false
    }
  }
  return true
}

function buildSBendShot(samples,startT){
  const endAll=samples.at(-1).time
  if(startT<7.5||startT+3.5>endAll)return null
  const aspect=16/9
  for(let dt=2.95;dt<=4.25;dt+=.18){
    const passIdx=findSampleIndex(samples,startT+dt)
    if(passIdx>=samples.length-3)break
    const pass=samples[passIdx]
    if(pass.speed<10||pass.s>=routeEnd-25)continue
    const outSide=sBendInfo(pass.s)
    if(outSide==null)continue
    for(const sideSign of [outSide,-outSide]){
      const lat=sideSign*4.42,h=sideSign<0?1.68:1.28
      const camPos=[x(pass.s)+lat,y(pass.s)+h,-pass.s]
      const appearT=startT+1.55
      const appearP=framePos(samples[findSampleIndex(samples,appearT)])
      const earlyP=framePos(samples[findSampleIndex(samples,startT+.80)])
      const midP=framePos(samples[findSampleIndex(samples,(appearT+pass.time)*.5)])
      if(!hasClearSightline(camPos,appearP)||!hasClearSightline(camPos,midP))continue
      const holdFOV=15
      const halfHFOV=Math.atan(Math.tan(holdFOV*Math.PI/360)*aspect)
      const ex=earlyP[0]-camPos[0],ez=earlyP[2]-camPos[2]
      const ax=appearP[0]-camPos[0],az=appearP[2]-camPos[2]
      const bEarly=Math.atan2(ex,-ez),bAppear=Math.atan2(ax,-az)
      let diff=bEarly-bAppear
      while(diff>Math.PI)diff-=2*Math.PI
      while(diff<-Math.PI)diff+=2*Math.PI
      if(Math.abs(diff)<.055)continue
      const sign=diff<0?-1:1
      const offsetAngle=Math.max(.05,halfHFOV*.92-Math.min(halfHFOV*.75,Math.abs(diff)*.55))
      const bAim=bAppear-sign*offsetAngle
      const distXZ=Math.hypot(ax,az)
      const aim=[camPos[0]+Math.sin(bAim)*distXZ,appearP[1]+.54,camPos[2]-Math.cos(bAim)*distXZ]
      if(!pointInFixedFrustum(camPos,aim,holdFOV,aspect,earlyP)&&pointInFixedFrustum(camPos,aim,holdFOV,aspect,appearP)){
        return {
          shot:{start:startT,name:'S弯候车',tripod:[pass.s,lat,h],baseFOV:32,hold:{aim,end:appearT,fov:holdFOV}},
          endT:Math.min(endAll,pass.time+.42)
        }
      }
    }
  }
  return null
}

function buildCarFocusedFixed(samples,startT,kind,sideSign){
  const endAll=samples.at(-1).time
  const startFr=samples[findSampleIndex(samples,startT)]
  const startP=framePos(startFr)

  if(kind===0){
    const pass=samples[findSampleIndex(samples,startT+2.85)]
    if(pass.time-startT<2.0||pass.time>endAll-.2||pass.s>=routeEnd-10)return null
    const s=pass.s,inGallery=s>-2315&&s<-2005
    if(s>295&&s<550&&sideSign<0)sideSign=1
    const lat=sideSign*(inGallery?3.95:4.15)
    const h=sideSign<0&&!inGallery?1.48:1.05
    const camPos=[x(s)+lat,y(s)+h,-s]
    const midP=framePos(samples[findSampleIndex(samples,startT+1.35)])
    if(!hasClearSightline(camPos,startP)||!hasClearSightline(camPos,midP))return null
    const endT=Math.min(endAll,pass.time-.08)
    if(endT-startT<2.1)return null
    return {
      shot:{start:startT,name:'长焦迎头',tripod:[s,lat,h],baseFOV:15,zoomTrack:true,leadBias:0},
      endT
    }
  }
  if(kind===1){
    const pass=samples[findSampleIndex(samples,startT+2.15)]
    const s=pass.s
    if(pass.time-startT<1.6||pass.time+.55>endAll||(s>-2315&&s<-2005)||s>=routeEnd-10)return null
    const inMeadow=s>1180&&s<1920,inAlpine=s<=-2450
    let lat=10.8,h=2.45,fov=27
    if(inAlpine){lat=sideSign*5.8;h=1.85;fov=34}
    else if(inMeadow){lat=sideSign*10.2;h=2.20;fov=27}
    const camPos=[x(s)+lat,y(s)+h,-s]
    if(!hasClearSightline(camPos,startP)||!hasClearSightline(camPos,framePos(pass)))return null
    return {
      shot:{start:startT,name:'路侧横摇',tripod:[s,lat,h],baseFOV:fov,leadBias:.85},
      endT:Math.min(endAll,pass.time+.58)
    }
  }
  if(kind===2){
    const pass=samples[findSampleIndex(samples,startT+2.30)]
    const s=pass.s
    if(pass.time-startT<1.7||pass.time+.35>endAll||s>=routeEnd-10)return null
    const inGallery=s>-2315&&s<-2005
    if(s>295&&s<550&&sideSign<0)sideSign=1
    const lat=sideSign*(inGallery?4.0:4.35)
    const h=sideSign<0&&!inGallery?1.22:.82
    const camPos=[x(s)+lat,y(s)+h,-s]
    const midP=framePos(samples[findSampleIndex(samples,startT+1.15)])
    if(!hasClearSightline(camPos,startP)||!hasClearSightline(camPos,midP))return null
    return {
      shot:{start:startT,name:'弯心定机',tripod:[s,lat,h],baseFOV:18.5,zoomTrack:true,leadBias:.50},
      endT:Math.min(endAll,pass.time+.35)
    }
  }
  if(kind===3){
    const s=Math.max(routeStart+5,startFr.s-9.0)
    if(startT+2.35>endAll||s>=routeEnd-45)return null
    const inGallery=s>-2315&&s<-2005,inMeadow=s>1180&&s<1920
    let lat=inMeadow&&sideSign<0?-5.2:5.35,h=3.65
    if(inGallery){lat=sideSign*4.05;h=1.85}
    const camPos=[x(s)+lat,y(s)+h,-s]
    const endT=Math.min(endAll,startT+2.45)
    const endP=framePos(samples[findSampleIndex(samples,endT-.15)])
    if(!hasClearSightline(camPos,startP)||!hasClearSightline(camPos,endP))return null
    const lookS=Math.min(routeEnd+35,startFr.s+45)
    const biasX=s>-220&&s<90?6.5:s>3180&&s<3320?5.0:0
    return {
      shot:{start:startT,name:'远景送车',tripod:[s,lat,h],baseFOV:34,vista:[x(lookS)+biasX,y(lookS)+1.1,-lookS]},
      endT
    }
  }
  return null
}

function cut(samples){
  if(!samples.length)return [{start:0,name:'追随'}]
  const shots=[]
  const endAll=samples.at(-1).time
  let cursor=0,rollingIdx=0,fixedRun=0,lastName='',sideToggle=-1,lastSBendEnd=-20

  function addRolling(dur){
    const until=Math.min(endAll,cursor+dur)
    if(until-cursor<.45)return
    let name=rollingSequence[rollingIdx++%rollingSequence.length]
    if(name===lastName)name=rollingSequence[rollingIdx++%rollingSequence.length]
    shots.push({start:cursor,name})
    lastName=name
    cursor=until
    fixedRun=0
  }

  // 1. Launch Focus (t=0): focus directly on the R32 on the starting line!
  const s0=samples[0].s,launchTargetS=s0+10.5
  let launchPassIdx=-1
  for(let i=1;i<samples.length;i++){
    if(samples[i].time>4.2)break
    if(samples[i].s>=launchTargetS){launchPassIdx=i;break}
  }
  if(launchPassIdx>0&&endAll>3.2){
    const launchEnd=Math.min(endAll,samples[launchPassIdx].time+.70)
    shots.push({start:0,name:'发车特写',tripod:[launchTargetS,-3.25,.88],baseFOV:24,zoomTrack:true,leadBias:.20})
    lastName='发车特写'
    cursor=launchEnd
    if(endAll-cursor>3.6)addRolling(3.0)
  }else{
    addRolling(Math.min(endAll,3.2))
  }

  // 2. Main Route: Fixed roadside tripods dominate, with S弯候车 at major S-bends!
  const cycle=[0,1,2,1,0,3,2]
  let cyclePos=0
  while(cursor<endAll-2.8){
    if(fixedRun>=5&&cursor+5.0<endAll){
      addRolling(2.6)
      continue
    }
    if(cursor-lastSBendEnd>=13.0&&lastName!=='S弯候车'){
      const sb=buildSBendShot(samples,cursor)
      if(sb){
        shots.push(sb.shot)
        cursor=sb.endT
        lastSBendEnd=sb.endT
        lastName=sb.shot.name
        sideToggle=-sideToggle
        fixedRun++
        continue
      }
    }
    let placed=false
    for(let attempt=0;attempt<cycle.length;attempt++){
      const kind=cycle[(cyclePos+attempt)%cycle.length]
      for(const side of [sideToggle,-sideToggle]){
        const cand=buildCarFocusedFixed(samples,cursor,kind,side)
        if(cand&&cand.shot.name!==lastName){
          shots.push(cand.shot)
          cursor=cand.endT
          lastName=cand.shot.name
          sideToggle=-side
          cyclePos=(cyclePos+attempt+1)%cycle.length
          fixedRun++
          placed=true
          break
        }
      }
      if(placed)break
    }
    if(!placed)addRolling(2.4)
  }
  if(samples.at(-1).finishTime!=null&&endAll>cursor+.2){
    shots.push({start:cursor,name:'侧前领航'})
  }else if(!shots.length){
    shots.push({start:0,name:'侧前领航'})
  }
  return shots
}

export const views=['自动','追随','领航','车头特写','侧后特写','俯拍','车内']
export function direct(cam,car,shot){
  const {s,offset,heading,time,speed}=car
  const cx=x(s)+offset,cz=-s,cy=y(s)
  const angle=.7*tangent(s)+.3*heading
  const fx=Math.sin(heading),fz=-Math.cos(heading)
  let fov=40,gain=1,doppler=1
  const drift=Math.sin(time*.64)
  if(shot.tripod){
    const [station,lateral,height]=shot.tripod
    const ex=x(station)+lateral,ey=y(station)+height,ez=-station
    cam.position.set(ex,ey,ez)
    const dx=ex-cx,dy=ey-(cy+.45),dz=ez-cz
    const range=Math.hypot(dx,dy,dz)
    const cutIn=smooth(shot.start,shot.start+.18,time)
    gain=cutIn*Math.min(1,.20+24/(range+12))
    if(range>.5&&speed>1){
      const vx=fx*speed,vz=fz*speed
      const radial=Math.max(-48,Math.min(48,(vx*dx+vz*dz)/range))
      doppler=Math.max(.88,Math.min(1.13,343/(343-radial)))
    }
    const lead=shot.leadBias??0
    const ax=cx+fx*lead,ay=cy+.68,az=cz+fz*lead
    if(shot.hold){
      const pan=smooth(shot.hold.end-.15,shot.hold.end+1.05,time)
      const [hx,hy,hz]=shot.hold.aim
      cam.lookAt(hx+(ax-hx)*pan,hy+(ay-hy)*pan,hz+(az-hz)*pan)
      const trackFOV=Math.max(22,Math.min(35,17+160/(range+5)))
      fov=shot.hold.fov*(1-pan)+trackFOV*pan
    }else if(shot.vista){
      const [vx,vy,vz]=shot.vista
      cam.lookAt(ax*.78+vx*.22,ay*.78+vy*.22,az*.78+vz*.22)
      fov=shot.baseFOV??34
    }else{
      cam.lookAt(ax,ay,az)
      const base=shot.baseFOV??28
      fov=shot.zoomTrack?Math.max(base,Math.min(36,base-1.5+170/(range+5))):base
    }
  }else{
    const sideWing=s>-2315&&s<-2005?-2.85:-3.65
    const rigs={
      '侧前领航':[6.0+.6*drift,-2.15,.88+.18*drift,32],
      '领航':[7.8+drift,-2.2,1.18+.28*drift,31],
      '侧翼跟拍':[.35+.25*drift,sideWing,.80+.10*drift,36],
      '追随':[-8.6,1.35*drift,2.65,40],
      '车头特写':[4.5+.35*drift,1.02+.28*drift,.66+.10*drift,34],
      '侧后特写':[-4.4,-2.25+.36*drift,1.02,37],
      '俯拍':[-10,2.8*drift,6.7,43]
    }
    const [forward,side,h,lens]=rigs[shot.name]??rigs['追随']
    const station=s+forward*Math.cos(angle)-side*Math.sin(angle)
    const lateral=cx+forward*Math.sin(angle)+side*Math.cos(angle)-x(station)
    cam.position.set(x(station)+Math.max(-4.45,Math.min(4.45,lateral)),y(station)+h,-station)
    const focus=shot.name==='车头特写'?1.35:shot.name==='侧前领航'?.45:shot.name==='侧后特写'?-1.1:0
    cam.lookAt(cx+focus*fx,y(s+focus*Math.cos(heading))+.72,cz+focus*fz)
    fov=lens
  }
  cam.fov=Math.min(105,2*Math.atan(Math.tan(fov*Math.PI/360)*Math.max(1,1.6/cam.aspect))*180/Math.PI)
  cam.updateProjectionMatrix()
  return {gain,doppler}
}
